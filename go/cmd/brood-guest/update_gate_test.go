//go:build linux

package main

import (
	"brood.dev/go/brood/proxmox/relay"
	"context"
	"net"
	"testing"
)

func TestUpdateAdmissionWinsRace(t *testing.T) {
	var g updateGate
	ctx := context.Background()
	cfg := relay.ClientConfig{HandleMessage: func(context.Context, relay.MessageRequest) relay.MessageResponse {
		return relay.MessageResponse{NotSent: true, Verdict: "offline"}
	}}
	g.wrap(&cfg)
	began, resume := make(chan struct{}), make(chan struct{})
	done := make(chan bool, 1)
	go func() { done <- g.tryDrain(func() bool { close(began); <-resume; return true }) }()
	<-began
	if r := cfg.HandleMessage(ctx, relay.MessageRequest{}); r.Verdict != "offline" {
		t.Fatal(r)
	}
	close(resume)
	if <-done {
		t.Fatal("drained across a newly admitted message")
	}
	if !g.tryDrain(func() bool { return true }) {
		t.Fatal("failed to drain idle guest")
	}
	if r := cfg.HandleMessage(ctx, relay.MessageRequest{}); !r.NotSent || r.Verdict != relay.UpdateNotSentVerdict {
		t.Fatal(r)
	}
	g.resume()
	if r := cfg.HandleMessage(ctx, relay.MessageRequest{}); r.Verdict != "offline" {
		t.Fatalf("admission not reopened after failed activation: %v", r)
	}
}
func TestUpdateAdmissionBlocksStaleIdle(t *testing.T) {
	var g updateGate
	cfg := relay.ClientConfig{HandleMessage: func(context.Context, relay.MessageRequest) relay.MessageResponse {
		return relay.MessageResponse{OK: true, Verdict: "delivered"}
	}}
	g.wrap(&cfg)
	cfg.HandleMessage(context.Background(), relay.MessageRequest{})
	if g.tryDrain(func() bool { return true }) {
		t.Fatal("receipt alone proves neither consumption nor idle")
	}
}
func TestUpdateAdmissionKeepsTerminalLease(t *testing.T) {
	var g updateGate
	a, b := net.Pipe()
	defer b.Close()
	cfg := relay.ClientConfig{DialTarget: func(context.Context) (net.Conn, error) { return a, nil }}
	g.wrap(&cfg)
	w, err := cfg.DialTarget(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if g.tryDrain(func() bool { return true }) {
		t.Fatal("drained open terminal")
	}
	w.Close()
	w.Close()
	if !g.tryDrain(func() bool { return true }) {
		t.Fatal("closed terminal still holds lease")
	}
	if _, err = cfg.DialTarget(context.Background()); err == nil {
		t.Fatal("opened terminal while draining")
	}
}
func TestUpdateAdmissionHoldsSessionMutations(t *testing.T) {
	var g updateGate
	entered, end := make(chan struct{}), make(chan struct{})
	cfg := relay.ClientConfig{SessionFactory: func(context.Context) func(context.Context, relay.SessionRequest) relay.SessionResponse {
		return func(context.Context, relay.SessionRequest) relay.SessionResponse {
			close(entered)
			<-end
			return relay.SessionResponse{OK: true, Outcome: "complete"}
		}
	}}
	g.wrap(&cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	call := cfg.SessionFactory(ctx)
	finished := make(chan struct{})
	go func() { call(ctx, relay.SessionRequest{Operation: "restart"}); close(finished) }()
	<-entered
	if g.tryDrain(func() bool { return true }) {
		t.Fatal("drained during session operation")
	}
	close(end)
	<-finished
}
