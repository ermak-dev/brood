package server

import (
	"brood.dev/go/brood/store"
	"context"
	"testing"
)

func TestSettledAgentReconnectionDoesNotReinstallService(t *testing.T) {
	m := new(provider)
	a := store.Agent{UID: "uid", Incarnation: 3, Operation: "start", OperationID: "start-1", Stage: "done", Phase: "running", Desired: "running"}
	if err := m.installAgent(context.Background(), nil, a); err != nil {
		t.Fatalf("transient disconnect reached SSH installation: %v", err)
	}
	a.Phase = "provisioning"
	if err := m.installAgent(context.Background(), nil, a); err != nil {
		t.Fatalf("next readiness pass reached installer: %v", err)
	}
	a.OperationID = "start-2"
	if err := m.installAgent(context.Background(), nil, a); err == nil {
		t.Fatal("new explicit start skipped installation")
	}
}
