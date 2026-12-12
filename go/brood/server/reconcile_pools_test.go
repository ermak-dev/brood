package server

import (
	"context"
	"fmt"
	"testing"
	"time"

	"brood.dev/go/brood/proxmox"
)

func TestReconcileAcrossPools(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s, first, _, _, _, create := cloneSetup(t)
	first.wait = func(string) error { return nil }
	if err := create(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	if err := create(ctx, "second"); err != nil {
		t.Fatal(err)
	}
	pool, other := otherPool(t, s, "other")
	if err := admitClone(ctx, s, pool, "other", "other", "third"); err != nil {
		t.Fatal(err)
	}
	agents, err := s.store.ListAgents(ctx, "swarm")
	if err != nil || len(agents) != 2 {
		t.Fatal(agents, err)
	}
	entered := make(chan string, 3)
	release := make(chan struct{})
	first.wait = func(id string) error {
		entered <- id
		select {
		case <-release:
		case <-ctx.Done():
		}
		return proxmox.ErrUncertain
	}
	other.wait = func(string) error {
		entered <- "other"
		select {
		case <-release:
		case <-ctx.Done():
		}
		return proxmox.ErrUncertain
	}
	done := make(chan struct{})
	go func() { s.provider.reconcileOnce(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	seen := map[string]bool{}
	for range 2 {
		select {
		case name := <-entered:
			seen[name] = true
		case <-time.After(time.Second):
			t.Fatalf("blocked pool prevented progress: %v", seen)
		}
	}
	if !seen["other"] || !seen[agents[0].UPID] {
		t.Fatal("wrong pool or out-of-order task", seen)
	}
	close(release)
	<-done
	select {
	case name := <-entered:
		if name != agents[1].UPID {
			t.Fatal(name)
		}
	default:
		t.Fatal("second task never ran")
	}
}

func TestReconcilePoolLimitAndCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s, _, _, _, _, _ := cloneSetup(t)
	entered := make(chan string, 6)
	for i := range 6 {
		name := fmt.Sprintf("pool%d", i)
		pool, pve := otherPool(t, s, name)
		if err := admitClone(ctx, s, pool, name, name, "agent"); err != nil {
			t.Fatal(err)
		}
		pve.wait = func(string) error { entered <- name; <-ctx.Done(); return ctx.Err() }
	}
	done := make(chan struct{})
	go func() { s.provider.reconcileOnce(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for range 4 {
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("independent pools did not start")
		}
	}
	select {
	case pool := <-entered:
		t.Fatalf("%s exceeded the concurrent pool limit", pool)
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("reconciliation did not stop")
	}
	if len(entered) != 0 {
		t.Fatal("started new requests after cancellation")
	}
}
