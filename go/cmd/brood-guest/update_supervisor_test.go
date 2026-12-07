//go:build linux

package main

import (
	"brood.dev/go/brood/proxmox/relay"
	"context"
	"testing"
	"time"
)

func TestRuntimeUpdateExitsCleanlyAfterRelayConnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r := newFake()
	observed := false
	d := dependencies{start: func(context.Context) (actorRuntime, error) { return r, nil }, relay: func(ctx context.Context, c relay.ClientConfig) error {
		c.SessionFactory(ctx)
		<-ctx.Done()
		return ctx.Err()
	}, update: func(ctx context.Context, _ relay.ClientConfig, _ *updateGate, connected <-chan struct{}) bool {
		select {
		case <-connected:
			observed = true
			return true
		case <-ctx.Done():
			return false
		}
	}}
	c, err := parseConfig(append(validEnv(t), "BROOD_GUEST_STAGE=runtime"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	if err = supervise(ctx, c, d); err != nil || !r.closed || !observed || ctx.Err() != nil {
		t.Fatalf("update shutdown: err=%v closed=%v connected=%v parent=%v", err, r.closed, observed, ctx.Err())
	}
}
