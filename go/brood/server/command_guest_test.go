package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"brood.dev/go/brood/auth"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

// Даже при неопределённом исходе отказ нельзя превращать в успех или отдавать частичные данные.
func TestGuestCommandReplies(t *testing.T) {
	data := json.RawMessage(`{"value":1}`)
	for _, outcome := range []string{"", "unconfirmed"} {
		result := command.Result{Outcome: outcome, Text: "partial", Data: data}
		r := commandSwarmResponse(result, errors.New("offline"))
		if r.OK || r.Text != "offline" || r.Outcome != outcome || len(r.Data) != 0 {
			t.Fatal(r)
		}
	}
	for outcome, ok := range map[string]bool{"rejected": false, "delivered": true, "completed": true, "accepted": true, "": true, "unconfirmed": false, "unknown": false, "failed": false, "refused": false, "unsupported": false, "queued": false} {
		r := commandSwarmResponse(command.Result{Outcome: outcome, Data: data}, nil)
		if r.OK != ok || r.Text != "(empty)" || r.Outcome != outcome || string(r.Data) != string(data) {
			t.Fatal(r)
		}
	}
}

// FEATURE: Единые исходы доставки send.
// SPEC: Только квитанция означает доставку; потеря ответа не вызывает повтор.
// IMPLEMENTATION: Флаги гостя переводятся в один исход для оператора и агента.
// RESULT: IMPLEMENTED — проверены оба пути отправки, включая потерю ответа.
// STATUS: DONE
func TestSendDelivery(t *testing.T) {
	ctx := t.Context()
	s, pve, _, _, _, create := cloneSetup(t)
	pve.wait = func(string) error { return nil }
	if err := create(ctx, "peer"); err != nil {
		t.Fatal(err)
	}
	from := store.Agent{UID: "other", Name: "source", SwarmID: "swarm"}
	inv := command.Invocation{Name: "send", Arguments: json.RawMessage(`{"to":"peer","message":"hello","wait_seconds":2}`)}
	for _, tc := range []struct {
		name  string
		reply relay.MessageResponse
		err   error
		want  string
	}{
		{"receipt", relay.MessageResponse{OK: true, Verdict: "idle timeout"}, nil, "delivered"},
		{"busy", relay.MessageResponse{Queued: true, Verdict: "busy"}, nil, "queued"},
		{"refusal", relay.MessageResponse{NotSent: true, Verdict: "offline"}, nil, "rejected"},
		{"legacy", relay.MessageResponse{Verdict: "delivered"}, nil, "unknown"},
		{"lost", relay.MessageResponse{}, errors.New("private"), "unknown"},
		{"contradiction", relay.MessageResponse{NotSent: true, Queued: true, Verdict: "busy"}, nil, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s.provider.deliverMessage = func(_ context.Context, _ string, _ int64, req relay.MessageRequest) (relay.MessageResponse, error) {
				calls++
				if req.WaitSec != 2 {
					t.Fatal(req)
				}
				return tc.reply, tc.err
			}
			result, err := s.sendOperatorCommand(ctx, "owner", "swarm", inv)
			peer := s.provider.sendFromAgent(ctx, from, "peer", "hello", 2)
			if calls != 2 || result.Outcome != tc.want || peer.Outcome != tc.want || peer.OK != (tc.want == "delivered") || (err != nil) != (tc.err != nil) || peer.Text == "private" {
				t.Fatalf("calls=%d result=%+v err=%v peer=%+v", calls, result, err, peer)
			}
		})
	}
	s.provider.deliverMessage = nil
	result, err := s.sendOperatorCommand(ctx, "owner", "swarm", inv)
	peer := s.provider.sendFromAgent(ctx, from, "peer", "hello", 2)
	if err == nil || result.Outcome != "rejected" || peer.OK || peer.Outcome != "rejected" {
		t.Fatal(result, err, peer)
	}
}

func TestSendDeliveryLegacyRouter(t *testing.T) {
	ctx := t.Context()
	s, pve, _, _, _, create := cloneSetup(t)
	pve.wait = func(string) error { return nil }
	for _, name := range []string{"sender", "peer"} {
		if err := create(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	from, err := s.store.LookupAgent(ctx, "swarm", "sender")
	if err != nil {
		t.Fatal(err)
	}
	route := s.provider.swarmMessageRouter()
	req := relay.MessageRequest{From: "sender", To: "peer", Body: "hello"}
	if got := route(from.UID, from.Incarnation, req); !got.NotSent {
		t.Error(got)
	}
	s.provider.deliverMessage = func(context.Context, string, int64, relay.MessageRequest) (relay.MessageResponse, error) {
		return relay.MessageResponse{NotSent: true, Verdict: "offline"}, nil
	}
	if got := route(from.UID, from.Incarnation, req); !got.NotSent || got.Verdict != "offline" {
		t.Error(got)
	}
}

func TestSendDeliveryHTTPCompatibility(t *testing.T) {
	ctx := t.Context()
	s, pve, _, _, _, create := cloneSetup(t)
	pve.wait = func(string) error { return nil }
	if err := create(ctx, "peer"); err != nil {
		t.Fatal(err)
	}
	token, csrf, err := auth.NewSessions(s.store, time.Hour).Start(ctx, "owner", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	handler := auth.NewService(s.store, auth.Config{}, time.Now).Middleware(http.HandlerFunc(s.handleCommand))
	for _, tc := range []struct {
		capability string
		lost       bool
		want       string
	}{{"", false, "completed"}, {"1", false, "delivered"}, {"", true, "unconfirmed"}, {"1", true, "unknown"}} {
		s.provider.deliverMessage = func(context.Context, string, int64, relay.MessageRequest) (relay.MessageResponse, error) {
			if tc.lost {
				return relay.MessageResponse{}, errors.New("offline")
			}
			return relay.MessageResponse{OK: true, Verdict: "receipt"}, nil
		}
		req := httptest.NewRequestWithContext(ctx, "POST", "/api/commands/send", strings.NewReader(`{"swarm_id":"swarm","arguments":{"to":"peer","message":"hello"}}`))
		req.SetPathValue("tool", "send")
		req.AddCookie(&http.Cookie{Name: auth.CookieSession, Value: token})
		req.Header.Set(auth.HeaderCSRF, csrf)
		req.Header.Set("X-Brood-Delivery-Outcomes", tc.capability)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		var result command.Result
		if tc.lost {
			if w.Code != 409 || w.Header().Get("X-Brood-Command-Outcome") != tc.want {
				t.Error(tc, w.Code, w.Header())
			}
		} else if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Outcome != tc.want {
			t.Error(tc, w.Code, w.Body)
		}
	}
}
