package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"brood.dev/go/brood/glmquota"
	"gopkg.in/yaml.v3"
)

type glmAccount struct {
	Provider string            `json:"provider"`
	KeyIndex int               `json:"keyIndex"`
	Buckets  []glmquota.Bucket `json:"buckets"`
	Error    string            `json:"error,omitempty"`
	key      string
}

func glmAccounts(path string) ([]glmAccount, error) {
	if path == "" {
		return []glmAccount{}, nil
	}
	const limit = 4 << 20
	invalid := errors.New("Check " + gatewayConfigSetting + " and retry; could not read the gateway configuration.")
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, invalid
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, invalid
	}
	// Не вызываем загрузчик шлюза: для чтения квот не нужны его плагины, нормализация и запись настроек.
	var cfg struct {
		Version *int `yaml:"config-version"`
		APIKeys struct {
			Groups []struct {
				Name     string
				BaseURL  string `yaml:"base-url"`
				Disabled bool
				Keys     []struct {
					Key    string `yaml:"api-key"`
					Weight *int
				}
			} `yaml:"openai-compatibility"`
		} `yaml:"api-keys"`
	}
	if yaml.Unmarshal(data, &cfg) != nil || cfg.Version != nil && *cfg.Version != 8 {
		return nil, invalid
	}
	out := make([]glmAccount, 0)
	for _, g := range cfg.APIKeys.Groups {
		u, err := url.Parse(strings.TrimSpace(g.BaseURL))
		if g.Disabled || err != nil || u.Scheme != "https" || u.User != nil {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if host != "api.z.ai" && host != "open.bigmodel.cn" || u.Port() != "" && u.Port() != "443" {
			continue
		}
		name := strings.TrimSpace(g.Name)
		if name == "" {
			name = host
		}
		for i, k := range g.Keys {
			key := strings.TrimSpace(k.Key)
			if key == "" || k.Weight != nil && *k.Weight <= 0 {
				continue
			}
			out = append(out, glmAccount{Provider: name, KeyIndex: i, key: key, Buckets: []glmquota.Bucket{}})
		}
	}
	return out, nil
}

func (s *Server) mountGLMQuota(path string, fetch func(context.Context, string) ([]glmquota.Bucket, error)) {
	// Один опрос на сервер: параллельные обновления панели не умножают поток запросов к поставщику.
	busy := make(chan struct{}, 1)
	s.mux.Handle("GET /api/admin/glm-quota", s.adminLLM(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			writeDetail(w, 429, "Quota refresh already in progress; retry later.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		accounts, err := glmAccounts(path)
		if err != nil {
			writeDetail(w, 503, err.Error())
			return
		}
		jobs := make(chan int)
		var wg sync.WaitGroup
		for range min(4, len(accounts)) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					a := &accounts[i]
					if ctx.Err() == nil {
						b, err := fetch(ctx, a.key)
						if err == nil {
							if b != nil {
								a.Buckets = b
							}
							continue
						}
					}
					a.Error = "Quota unavailable; retry later."
				}
			}()
		}
		for i := range accounts {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
		writeJSON(w, 200, struct {
			Accounts []glmAccount `json:"accounts"`
		}{accounts})
	})))
}
