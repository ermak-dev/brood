package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
    - name: China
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
	var mu sync.Mutex
	seen := map[string]int{}
	s.mountGLMQuota(path, func(ctx context.Context, key string) ([]glmquota.Bucket, error) {
		mu.Lock()
		defer mu.Unlock()
		seen[key]++
		if _, ok := ctx.Deadline(); !ok {
			t.Error("missing deadline")
		}
		if key == "secret-two" {
			return nil, errors.New("secret-two upstream detail")
		}
		return []glmquota.Bucket{{Window: "5h", RemainingFraction: 0.25}}, nil
	})
	handler := auth.NewService(st, auth.Config{}, time.Now).Middleware(s.mux)
	get := func(token string, status int) string {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/admin/glm-quota", nil)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: auth.CookieSession, Value: token})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status %d, want %d", w.Code, status)
		}
		return strings.TrimSpace(w.Body.String())
	}
	get("", 401)
	get(member, 403)
	if len(seen) != 0 {
		t.Fatal("unauthorized upstream fetch")
	}
	const want = `{"accounts":[{"provider":"Intl","keyIndex":0,"buckets":[{"window":"5h","remainingFraction":0.25}]},{"provider":"Intl","keyIndex":2,"buckets":[],"error":"Quota unavailable; retry later."},{"provider":"China","keyIndex":0,"buckets":[{"window":"5h","remainingFraction":0.25}]}]}`
	if got := get(admin, 200); got != want {
		t.Errorf("unexpected quota response: %s", got)
	}
	if len(seen) != 3 || seen["secret-one"] != 1 || seen["secret-two"] != 1 || seen["secret-three"] != 1 {
		t.Fatal("unexpected upstream credentials")
	}
	write(strings.Replace(config, "secret-one", "rotated-secret", 1))
	get(admin, 200)
	if seen["rotated-secret"] != 1 || seen["secret-one"] != 1 {
		t.Fatal("rotation not observed")
	}
	write("api-keys: {}\n")
	if got := get(admin, 200); got != `{"accounts":[]}` {
		t.Error("expected empty accounts")
	}
	write("api-keys: leaked-secret")
	if got := get(admin, 503); strings.Contains(got, "leaked-secret") {
		t.Fatal("raw configuration error")
	}
}
