package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"brood.dev/go/brood/clientapi"
)

// Функция: отказ от пересоздания агентов при сборке образа.
// Контракт: только --keep-agents меняет запрос; --no-wait меняет лишь вывод и ожидание.
func TestBuildRolloutOptions(t *testing.T) {
	t.Chdir(t.TempDir())
	if out, err := exec.Command("git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	if err := os.WriteFile("brood.yaml", []byte("- hosts: all\n  vars:\n    brood:\n      project: demo\n  tasks:\n    - ping: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("BROOD_EXECUTION_MODE", "operator")
	for _, tc := range []struct {
		name                 string
		args                 []string
		query, state, output string
	}{
		{"default", nil, "", "ready", "image img ready\n"},
		{"no wait", []string{"--no-wait", "--pool", "a+b"}, "?pool=a%2Bb", "building", "img\n"},
		{"keep agents", []string{"--keep-agents"}, "?keep_agents=true", "ready", "image img ready\n"},
		{"combined", []string{"--keep-agents", "--pool", "a+b", "--no-wait"}, "?keep_agents=true&pool=a%2Bb", "building", "img\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == "PUT" && r.RequestURI == "/api/projects/sync":
					fmt.Fprint(w, `{"id":"p"}`)
				case r.Method == "POST" && r.RequestURI == "/api/projects/p/images"+tc.query:
					fmt.Fprintf(w, `{"id":"img","state":%q}`, tc.state)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.RequestURI)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			dir, err := stateDir()
			if err != nil {
				t.Fatal(err)
			}
			store, err := clientapi.NewSessionStore(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Save(srv.URL, clientapi.StoredSession{Session: "session", CSRF: "csrf"}); err != nil {
				t.Fatal(err)
			}
			if err := store.SetCurrent(srv.URL); err != nil {
				t.Fatal(err)
			}
			var out, diag bytes.Buffer
			if status := runWithIO(t.Context(), append([]string{"build"}, tc.args...), nil, &out, &diag); status != 0 || out.String() != tc.output {
				t.Fatalf("status %d, output %q, stderr %q", status, out.String(), diag.String())
			}
		})
	}
}
