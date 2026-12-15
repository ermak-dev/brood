package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"brood.dev/go/brood/auth"
	"brood.dev/go/brood/store"
)

func TestProjectReadAccess(t *testing.T) {
	ctx := t.Context()
	cfg := Config{DBPath: filepath.Join(t.TempDir(), "test.db"), SessionSecret: make([]byte, 32)}
	s, err := New(ctx, cfg, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.store.CreateProject(ctx, store.Project{ID: "p", Name: "test"}))
	for _, name := range []string{"admin", "owner", "member", "outsider"} {
		must(s.store.CreateUser(ctx, store.User{ID: name, Username: name, IsAdmin: name == "admin"}))
	}
	must(s.store.AddMember(ctx, "p", "member"))
	must(s.store.AddMember(ctx, "p", "owner"))
	_, err = s.store.SetProjectOwner(ctx, "admin", "p", 0, "owner", func(context.Context) bool { return true })
	must(err)
	sessions := auth.NewSessions(s.store, time.Hour)
	handler := s.Handler()
	for name, want := range map[string]int{"": 401, "outsider": 404, "member": 200, "owner": 200, "admin": 200} {
		var token, csrf string
		if name != "" {
			token, csrf, err = sessions.Start(ctx, name, time.Now())
			must(err)
		}
		// Бюджет раскрывает расход чужих роёв даже участнику проекта.
		req := httptest.NewRequest(http.MethodGet, "/api/projects/p/budget", nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieSession, Value: token})
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		budgetStatus := 403
		if name == "admin" || name == "" {
			budgetStatus = want
		}
		if res.Code != budgetStatus {
			t.Errorf("%q reading budget: %d", name, res.Code)
		}
		if name != "" {
			for _, body := range []string{`{"limit":"0"}`, `{"limit":null}`, `{"limit":"-1"}`, `{}`} {
				req := httptest.NewRequest(http.MethodPut, "/api/projects/p/budget", strings.NewReader(body))
				req.AddCookie(&http.Cookie{Name: auth.CookieSession, Value: token})
				req.Header.Set(auth.HeaderCSRF, csrf)
				res := httptest.NewRecorder()
				handler.ServeHTTP(res, req)
				code := 403
				if name == "admin" {
					code = 200
					if body == `{}` || strings.Contains(body, "-1") {
						code = 400
					}
				}
				if res.Code != code || code == 200 && !strings.Contains(res.Body.String(), strings.TrimSuffix(body, "}")[1:]) {
					t.Errorf("%q updating budget: %d %s", name, res.Code, res.Body.String())
				}
			}
		}
		for _, path := range []string{"members", "owner", "repository", "images"} {
			r := httptest.NewRequest(http.MethodGet, "/api/projects/p/"+path, nil)
			if name != "" {
				r.AddCookie(&http.Cookie{Name: auth.CookieSession, Value: token})
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != want {
				t.Errorf("%q reading %s: got %d, want %d", name, path, w.Code, want)
			}
		}
	}
}

func TestPublicUserRows(t *testing.T) {
	if rows := publicUserRows(nil); rows == nil || len(rows) != 0 {
		t.Fatal("an empty list must encode as []")
	}
	name := "Ada"
	users := []store.User{
		{ID: "private", Username: "a", PasswordHash: "secret", IsAdmin: true},
		{Username: "b", DisplayName: &name, Disabled: true},
	}
	data, err := json.Marshal(publicUserRows(users))
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"username": "a", "display_name": "", "is_admin": true, "disabled": false},
		{"username": "b", "display_name": "Ada", "is_admin": false, "disabled": true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unexpected public fields: %s", data)
	}
}
