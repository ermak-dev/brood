package clientapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"brood.dev/go/brood/command"
)

// BUG: Redacting untrusted error bodies also hides warnings about unknown effects.
// SPEC: Only fixed command outcome metadata becomes a static warning; body/header contents never become diagnostics.
func TestCommandErrorPreservesSafeUnconfirmedWarning(t *testing.T) {
	for _, header := range []string{"unconfirmed", "unknown", "unexpected-secret-header"} {
		t.Run(header, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Brood-Command-Outcome", header)
				w.WriteHeader(409)
				io.WriteString(w, `{"detail":"synthetic-password synthetic-cookie"}`)
			}))
			defer server.Close()
			c, _ := New(server.URL)
			_, err := (CommandExecutor{Client: c, SwarmID: "scope"}).Execute(context.Background(), command.Invocation{Name: "restart", Arguments: json.RawMessage(`{"name":"master"}`)})
			if err == nil {
				t.Fatal("error status reported success")
			}
			message := err.Error()
			if strings.Contains(message, "synthetic-") || strings.Contains(message, "unexpected-secret-header") {
				t.Fatal("untrusted error data disclosed")
			}
			want := header == "unconfirmed" || header == "unknown"
			if strings.Contains(message, "outcome is unconfirmed") != want {
				t.Fatalf("warning presence differs: %v", err)
			}
			if want && !strings.Contains(message, "check before retrying") {
				t.Fatal("retry warning missing")
			}
		})
	}
}

func TestSendDelivery(t *testing.T) {
	for _, tc := range []struct {
		status             int
		header, body, want string
	}{
		{200, "", `{"outcome":"invented"}`, "unknown"},
		{200, "", `{"outcome":"completed"}`, "delivered"},
		{200, "", `{"outcome":"unconfirmed"}`, "unknown"},
		{200, "", `{}`, "unknown"},
		{409, "rejected", `{}`, "rejected"},
		{409, "unconfirmed", `{}`, "unknown"},
		{403, "", `{}`, "unknown"},
		{403, "rejected", `{}`, "rejected"},
		{502, "", `{}`, "unknown"},
	} {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.Header.Get("X-Brood-Delivery-Outcomes") != "1" {
				t.Error("missing delivery capability")
			}
			w.Header().Set("X-Brood-Command-Outcome", tc.header)
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		}))
		c, _ := New(server.URL)
		result, err := (CommandExecutor{Client: c, SwarmID: "scope"}).Execute(t.Context(), command.Invocation{Name: "send", Arguments: json.RawMessage(`{"to":"peer","message":"hello"}`)})
		server.Close()
		if calls != 1 || result.Outcome != tc.want || (err != nil) != (tc.status != 200) {
			t.Errorf("%+v: calls=%d result=%+v err=%v", tc, calls, result, err)
		}
	}
}
