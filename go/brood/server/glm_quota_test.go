package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"brood.dev/go/brood/auth"
	"brood.dev/go/brood/glmquota"
	"brood.dev/go/brood/store"
)

func TestNoEmbeddedGatewayHasNoGLMAccounts(t *testing.T) {
	accounts, err := glmAccounts("")
	if err != nil || accounts == nil || len(accounts) != 0 {
		t.Fatalf("expected an empty account list without an embedded gateway, got %v, %v", accounts, err)
	}
}

// FEATURE: Раздельные обнаружение и запрос квоты.
// IMPLEMENTATION: Общий семафор ограничивает только обращения к поставщику.
// RESULT: IMPLEMENTED — список читается локально, запрос одного ключа ждёт свободного места.
// STATUS: DONE
// SPEC: Только администратор читает квоту выбранного ключа из актуальной конфигурации.
func TestGLMQuota(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	token := func(name string, admin bool) string {
		t.Helper()
		if err := st.CreateUser(ctx, store.User{ID: name, Username: name, IsAdmin: admin}); err != nil {
			t.Fatal(err)
		}
		token, _, err := auth.NewSessions(st, time.Hour).Start(ctx, name, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	member, admin := token("member", false), token("admin", true)
	const config = `config-version: 8
access:
  api-keys: [frontend-secret]
api-keys:
  openai-compatibility:
    - name: Intl
      base-url: https://api.z.ai/api/coding/paas/v4
      keys: [{api-key: secret-one}, {api-key: ''}, {api-key: secret-two}, {api-key: unused-secret, weight: 0}]
    - name: Intl
      base-url: https://open.bigmodel.cn/api/coding/paas/v4
      keys: [{api-key: secret-three}]
    - {name: Off, disabled: true, base-url: https://api.z.ai, keys: [{api-key: disabled-secret}]}
    - {name: Spoof, base-url: 'https://api.z.ai.evil.test', keys: [{api-key: wrong-secret}]}
    - {name: Http, base-url: 'http://api.z.ai', keys: [{api-key: wrong-secret}]}
    - {name: Userinfo, base-url: 'https://api.z.ai@evil.test', keys: [{api-key: wrong-secret}]}
`
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(config)
	s := Server{mux: http.NewServeMux()}
	var calls atomic.Int32
	var gated atomic.Bool
	entered := make(chan struct{}, 8)
	release := make(chan struct{})
	defer close(release)
	s.mountGLMQuota(path, func(ctx context.Context, key string) (*glmquota.Quota, error) {
		calls.Add(1)
		if _, ok := ctx.Deadline(); !ok {
			t.Error("no provider deadline")
		}
		if gated.Load() {
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		} else if key != "rotated-secret" {
			return nil, errors.New(key)
		}
		return &glmquota.Quota{Groups: []glmquota.Group{{DisplayName: "GLM Coding Plan", Buckets: []glmquota.Bucket{{Window: "5h", RemainingFraction: 0.25}}}}}, nil
	})
	handler := auth.NewService(st, auth.Config{}, time.Now).Middleware(s.mux)
	request := func(ctx context.Context, token, suffix string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, "GET", "/api/admin/glm-quota"+suffix, nil)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: auth.CookieSession, Value: token})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	get := func(token, suffix string, status int) string {
		t.Helper()
		w := request(ctx, token, suffix)
		if w.Code != status {
			t.Fatalf("status %d, want %d", w.Code, status)
		}
		return strings.TrimSpace(w.Body.String())
	}
	for _, suffix := range []string{"", "/unknown"} {
		get("", suffix, 401)
		get(member, suffix, 403)
	}
	get(admin, "/unknown", 404)
	list := get(admin, "", 200)
	var discovery struct {
		Accounts []struct {
			ID       string `json:"id"`
			Provider string `json:"provider"`
			KeyIndex int    `json:"keyIndex"`
		} `json:"accounts"`
	}
	d := json.NewDecoder(strings.NewReader(list))
	d.DisallowUnknownFields()
	if err := d.Decode(&discovery); err != nil {
		t.Fatal(err)
	}
	if len(discovery.Accounts) != 3 {
		t.Fatalf("unexpected discovery: %s", list)
	}
	ids := map[string]bool{}
	for i, a := range discovery.Accounts {
		if ids[a.ID] || !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(a.ID) || a.Provider != "Intl" || a.KeyIndex != []int{0, 2, 0}[i] {
			t.Fatal("invalid account identity")
		}
		ids[a.ID] = true
	}
	if calls.Load() != 0 || strings.Contains(list, "secret") {
		t.Fatal("discovery leaked or used credentials")
	}
	id := "/" + discovery.Accounts[0].ID
	write(strings.Replace(config, "secret-one", "rotated-secret", 1))
	if get(admin, "", 200) != list {
		t.Fatal("rotation changed discovery")
	}
	if got := get(admin, id, 200); got != `{"groups":[{"displayName":"GLM Coding Plan","buckets":[{"window":"5h","remainingFraction":0.25}]}]}` {
		t.Fatal(got)
	}
	if got := get(admin, "/"+discovery.Accounts[1].ID, 502); strings.Contains(got, "secret") {
		t.Fatal("raw upstream error")
	}
	if calls.Load() != 2 {
		t.Fatal("detail fetched more than one account")
	}
	write("api-keys: {}\n")
	if get(admin, "", 200) != `{"accounts":[]}` {
		t.Fatal("expected empty discovery")
	}
	get(admin, id, 404)
	write("api-keys: leaked-secret")
	for _, suffix := range []string{"", id} {
		if strings.Contains(get(admin, suffix, 503), "leaked-secret") {
			t.Fatal("raw config error")
		}
	}
	if calls.Load() != 2 {
		t.Fatal("invalid config or removed account caused provider call")
	}
	t.Run("refresh all queues behind four shared slots", func(t *testing.T) {
		var groups strings.Builder
		for i := range 7 {
			fmt.Fprintf(&groups, "    - {name: Account%d, base-url: https://api.z.ai, keys: [{api-key: test}]}\n", i)
		}
		write("api-keys:\n  openai-compatibility:\n" + groups.String())
		if err := json.Unmarshal([]byte(get(admin, "", 200)), &discovery); err != nil || len(discovery.Accounts) != 7 {
			t.Fatal("expected seven accounts")
		}
		gated.Store(true)
		results := make(chan int, 7)
		for _, a := range discovery.Accounts {
			go func(id string) { results <- request(ctx, admin, "/"+id).Code }(a.ID)
		}
		for range 4 {
			select {
			case <-entered:
			case <-time.After(time.Second * 3):
				t.Fatal("slots did not fill")
			}
		}
		short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		w := request(short, admin, "/"+discovery.Accounts[0].ID)
		if w.Code != 504 || len(entered) != 0 {
			t.Fatal("queued request ignored deadline or exceeded concurrency limit")
		}
		for range 7 {
			select {
			case release <- struct{}{}:
			case <-time.After(3 * time.Second):
				t.Fatal("refresh rejected instead of queued")
			}
		}
		for range 7 {
			if <-results != 200 {
				t.Fatal("refresh failed")
			}
		}
	})
}
