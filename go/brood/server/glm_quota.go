package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"brood.dev/go/brood/glmquota"
	"gopkg.in/yaml.v3"
)

type glmAccount struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	KeyIndex int    `json:"keyIndex"`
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
	type identity struct{ name, host string }
	occurrences := map[identity]int{}
	for _, g := range cfg.APIKeys.Groups {
		u, err := url.Parse(strings.TrimSpace(g.BaseURL))
		if err != nil || u.Scheme != "https" || u.User != nil {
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
		// Номер различает одноимённые группы без привязки к секретам или порядку остальных групп.
		group := identity{name, host}
		ordinal := occurrences[group]
		occurrences[group]++
		if g.Disabled {
			continue
		}
		for i, k := range g.Keys {
			key := strings.TrimSpace(k.Key)
			if key == "" || k.Weight != nil && *k.Weight <= 0 {
				continue
			}
			id := sha256.Sum256([]byte(fmt.Sprintf("%q/%s/%d/%d", name, host, ordinal, i)))
			out = append(out, glmAccount{ID: fmt.Sprintf("%x", id), Provider: name, KeyIndex: i, key: key})
		}
	}
	return out, nil
}

func (s *Server) mountGLMQuota(path string, fetch func(context.Context, string) (*glmquota.Quota, error)) {
	slots := make(chan struct{}, 4)
	handle := func(pattern string, serve func(http.ResponseWriter, *http.Request, []glmAccount)) {
		s.mux.Handle(pattern, s.adminLLM(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			accounts, err := glmAccounts(path)
			if err != nil {
				writeDetail(w, 503, err.Error())
				return
			}
			serve(w, r, accounts)
		})))
	}
	handle("GET /api/admin/glm-quota", func(w http.ResponseWriter, _ *http.Request, accounts []glmAccount) {
		writeJSON(w, 200, struct {
			Accounts []glmAccount `json:"accounts"`
		}{accounts})
	})
	handle("GET /api/admin/glm-quota/{id}", func(w http.ResponseWriter, r *http.Request, accounts []glmAccount) {
		for _, a := range accounts {
			if a.ID != r.PathValue("id") {
				continue
			}
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
			}
			if ctx.Err() != nil {
				writeDetail(w, 504, "Quota refresh timed out; retry later.")
				return
			}
			quota, err := fetch(ctx, a.key)
			if err != nil {
				writeDetail(w, 502, "Quota unavailable; retry later.")
				return
			}
			writeJSON(w, 200, quota)
			return
		}
		writeDetail(w, 404, "Quota account not found; refresh the account list.")
	})
}
