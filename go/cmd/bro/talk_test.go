package main

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"brood.dev/go/brood/clientapi"
	catalog "brood.dev/go/brood/command"
)

// delivery переводит исход send в ответ человеку. delivered — успех; queued
// (#341) и unconfirmed — не успех, но не ошибка: текст объясняет, что дальше.
func TestDeliveryVerdicts(t *testing.T) {
	for _, tc := range []struct {
		name      string
		result    catalog.Result
		err       error
		verdict   string
		delivered bool
		failure   bool
	}{
		{"typed", catalog.Result{Outcome: "delivered"}, nil, "delivered to worker", true, false},
		{"rejected", catalog.Result{Outcome: "rejected", Text: "offline"}, nil, "not sent to worker: offline", false, false},
		{"unknown", catalog.Result{Outcome: "unknown"}, nil, "delivery to worker unknown; do not resend before checking with: bro tail worker", false, false},
		{"delivered", catalog.Result{Outcome: "completed"}, nil, "delivered to worker", true, false},
		{"queued", catalog.Result{Outcome: "queued", Text: "queued behind the running turn; the session reads it when the turn ends, do not send it again"}, nil, "queued behind the running turn; the session reads it when the turn ends, do not send it again; check with: bro tail worker", false, false},
		{"unconfirmed", catalog.Result{Outcome: "unconfirmed"}, nil, "sent to worker; delivery not confirmed, check with: bro tail worker", false, false},
		{"unconfirmed refusal", catalog.Result{}, &clientapi.CommandError{Unconfirmed: true}, "sent to worker; delivery not confirmed, check with: bro tail worker", false, false},
		{"offline", catalog.Result{}, &clientapi.CommandError{Reason: "not sent: the agent is not connected; check its state with agents"}, "worker is not connected; not sent", false, false},
		{"other failure", catalog.Result{}, errors.New("boom"), "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verdict, delivered, err := delivery("worker", tc.result, tc.err)
			if verdict != tc.verdict || delivered != tc.delivered || (err != nil) != tc.failure {
				t.Fatalf("%q %v %v", verdict, delivered, err)
			}
		})
	}
}

type sendExecutor struct {
	outcome string
	err     error
}

func (e sendExecutor) Execute(context.Context, catalog.Invocation) (catalog.Result, error) {
	return catalog.Result{Outcome: e.outcome, Text: "receipt"}, e.err
}
func TestGuestSendDelivery(t *testing.T) {
	for _, tc := range []sendExecutor{{"delivered", nil}, {"unknown", nil}, {"rejected", errors.New("receipt")}, {"queued", errors.New("receipt")}} {
		var out bytes.Buffer
		c := command{out: &out}
		err := c.catalogCommand(t.Context(), []string{"send", "peer", "hello"}, tc, catalog.Specs())
		if (err == nil) != (tc.outcome == "delivered") || out.String() != "receipt\noutcome: "+tc.outcome+"\n" {
			t.Errorf("%s: %q %v", tc.outcome, out.String(), err)
		}
	}
}
