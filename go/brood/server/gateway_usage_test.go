package server

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"brood.dev/go/brood/store"
)

// FEATURE: расход из ответа шлюза, а не из запроса агента.
// SPEC: итоги потока накопительные; неполный ответ не означает нулевой расход.
// IMPLEMENTATION: границы событий и итоговые счётчики проверены через прокси.
// RESULT: IMPLEMENTED
// STATUS: DONE
func TestGatewayUsage(t *testing.T) {
	stream := `data: {"type":"message_start","message":{"usage":{"input_tokens":4,"cache_read_input_tokens":6,"output_tokens":1}}}` + "\r\n\r\n" +
		`data: {"type":"message_delta","usage":{"output_tokens":2}}

data: {"type":"message_delta","usage":{"output_tokens":3}}

`
	for _, tc := range []struct {
		body   string
		stream bool
		total  int64
	}{
		{stream + "data: {\"type\":\"message_stop\"}\n\n", true, 13},
		{stream, true, 0},
		{`data: {"type":"message_delta",
data: "usage":{"input_tokens":3,"output_tokens":2}}

data: {"type":"message_stop"}

data: [DONE]

`, true, 5},
		{`{"usage":{"input_tokens":9,"output_tokens":3,"cache_creation_input_tokens":4}}`, false, 16},
		{`{"content":[{"usage":{"input_tokens":99}}]}`, false, 0},
		{`{"usage":{"input_tokens":0,"output_tokens":0}}`, false, 0},
		{`{"usage":{"input_tokens":-1,"output_tokens":2}}`, false, 0},
		{`{"usage":{"input_tokens":10}}`, false, 0},
	} {
		var meter gatewayMeter
		meter.stream = tc.stream
		for i := range len(tc.body) {
			if n, err := io.WriteString(&meter, tc.body[i:i+1]); n != 1 || err != nil {
				t.Fatal(n, err)
			}
		}
		tokens, ok := meter.result()
		if ok != (tc.total > 0) || ok && tokens.Total() != tc.total {
			t.Errorf("%q: %+v %v", strings.TrimSpace(tc.body), tokens, ok)
		}
	}
}

func TestGatewayAttribution(t *testing.T) {
	ctx := t.Context()
	s, pve, _, _, _, create := cloneSetup(t)
	pve.wait = func(string) error { return nil }
	if err := create(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	a, err := s.store.GetAgent(ctx, pve.uid)
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped")
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.store.BeginAgentOperation(ctx, a.UID, a.Revision, "boot", "start")
	if err != nil {
		t.Fatal(err)
	}
	limit := int64(4)
	if err := s.store.SetProjectBudget(ctx, "project", &limit); err != nil {
		t.Fatal(err)
	}
	const response = `{"usage":{"input_tokens":3,"output_tokens":1}}`
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer backend" {
			t.Error("unexpected credential")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, response)
	}))
	defer backend.Close()
	handler := s.agentLLMHandler(Config{CLIProxyURL: backend.URL, CLIProxyAPIKey: "backend"})
	token := guestToken(s.provider.registry.relaySecret, a.UID, a.Incarnation)
	send := func(op, credential string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", agentLLMPrefix+a.UID+"/1/v1/"+op, strings.NewReader(`{"usage":{"input_tokens":1000},"agent":"someone"}`))
		req.Header.Set("Authorization", "Bearer "+credential)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want || want == 200 && res.Body.String() != response {
			t.Fatalf("unexpected response %d", res.Code)
		}
	}
	send("messages", "wrong", 401)
	send("messages/count_tokens", token, 200)
	send("messages", token, 200)
	if err := create(ctx, "second"); !errors.Is(err, store.ErrBudgetExceeded) || pve.clones != 1 {
		t.Fatal(err, pve.clones)
	}
	send("messages", token, 200)
	r, err := s.store.ProjectBudget(ctx, "project")
	if err != nil || r.Status != "exhausted" || r.Tokens != 8 || r.Requests != 2 || r.Unavailable != 0 || len(r.Agents) != 1 || r.Agents[0].Agent != "first" || r.Agents[0].Swarm != "project/swarm" {
		t.Fatal(r, err)
	}
	// Клиент может закрыть соединение сразу после message_stop: EOF ещё нет.
	for range 2 {
		if err := s.store.BeginGatewayRequest(ctx, a.UID, 1); err != nil {
			t.Fatal(err)
		}
	}
	body := &meteredBody{ReadCloser: io.NopCloser(strings.NewReader(`data: {"type":"message_delta","usage":{"input_tokens":1,"output_tokens":2}}

data: {"type":"message_stop"}

`)), store: s.store, uid: a.UID, meter: gatewayMeter{stream: true}}
	if _, err := body.Read(make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	check := func() {
		r, err := s.store.ProjectBudget(ctx, "project")
		if err != nil || r.Tokens != 11 || r.Unavailable != 1 {
			t.Fatal(r, err)
		}
	}
	check()
	for range 2 {
		if _, err := body.Read(make([]byte, 128)); err != io.EOF {
			t.Fatal(err)
		}
	}
	check()

}
