//go:build linux

package guest

import (
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"brood.dev/go/brood/proxmox/relay"
)

// FEATURE: Передача вложений через локальный шлюз.
// SPEC: Только адрес текущего поколения, отдельные лимиты, без чужих заголовков и перенаправлений.
// IMPLEMENTATION: Шлюз формирует новый запрос к закреплённому серверу.
// RESULT: IMPLEMENTED — запросы вне контракта не доходят до сервера.
// STATUS: DONE
func TestAttachmentGateway(t *testing.T) {
	const path = "/_brood/attachments"
	const form = "multipart/form-data; boundary=example"
	token := strings.Repeat("x", 43)
	id := strings.Repeat("a", 32)
	var calls atomic.Int32
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.RequestURI() != "/api/proxmox/attachments/actor/3" || r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("Cookie") != "" {
			t.Error("route or credentials changed")
		}
		w.Header().Set("Set-Cookie", "bad=1")
		if r.Method == "POST" {
			n, err := io.Copy(io.Discard, r.Body)
			if err != nil || n != 9<<20 || r.Header.Get("Content-Type") != form || r.Header.Get("X-Brood-Transfer") != "" {
				t.Error(n, err)
			}
			io.WriteString(w, "ok")
			return
		}
		switch r.Header.Get("X-Brood-Transfer") {
		case id:
			io.WriteString(w, "data")
		case strings.Repeat("b", 32):
			http.Redirect(w, r, "/other", 302)
		case strings.Repeat("c", 32):
			w.Header().Set("Content-Length", "10485761")
			w.WriteHeader(200)
		default:
			t.Error("invalid transfer")
		}
	}))
	defer backend.Close()
	h, err := NewModelGateway(relay.ClientConfig{URL: "wss" + strings.TrimPrefix(backend.URL, "https"), ActorUID: "actor", Generation: 3, Token: token, CAPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: backend.Certificate().Raw})})
	if err != nil {
		t.Fatal(err)
	}
	run := func(method, suffix, transfer, content, origin string, size int) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path+suffix, strings.NewReader(strings.Repeat("a", size)))
		req.Host = modelAddress
		req.Header.Set("Cookie", "x=bad")
		req.Header.Set("Authorization", "Bearer bad")
		req.Header.Set("Content-Type", content)
		req.Header.Set("X-Brood-Transfer", transfer)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	for _, w := range []*httptest.ResponseRecorder{
		run("GET", "", id, "", "evil", 0),
		run("GET", "?x=y", id, "", "", 0),
		run("GET", "", "", "", "", 0),
		run("GET", "", strings.ToUpper(id), "", "", 0),
		run("GET", "", id, "", "", 1),
		run("POST", "", "", form, "", (10<<20)+16385),
		run("POST", "", "", "application/json", "", 1),
		run("DELETE", "", id, "", "", 0),
	} {
		if w.Code < 400 {
			t.Fatal(w.Code)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid request forwarded")
	}
	for w, want := range map[*httptest.ResponseRecorder]string{run("GET", "", id, "", "", 0): "data", run("POST", "", "", form, "", 9<<20): "ok"} {
		if w.Code != 200 || w.Body.String() != want || w.Header().Get("Set-Cookie") != "" {
			t.Fatal(w.Code, w.Body.Len())
		}
	}
	for _, s := range []string{"b", "c"} {
		if w := run("GET", "", strings.Repeat(s, 32), "", "", 0); w.Code != 502 || w.Header().Get("Location") != "" {
			t.Fatal(w.Code)
		}
	}
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
}
