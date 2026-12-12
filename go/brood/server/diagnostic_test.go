package server

import (
	"context"
	"testing"

	"brood.dev/go/brood/proxmox"
	"brood.dev/go/brood/store"
)

func TestTerminalRefusalSurvivesMessageChange(t *testing.T) {
	ctx := context.Background()
	s, pve, _, _, restart, create := cloneSetup(t)
	pve.refusal = proxmox.ErrPermission
	if err := create(ctx, "refused"); err != nil {
		t.Fatal(err)
	}
	a, err := s.store.GetAgent(ctx, pve.uid)
	if err != nil {
		t.Fatal(err)
	}
	if a.ErrorCode != store.CodeCloneRefused {
		t.Fatalf("unexpected code %q", a.ErrorCode)
	}
	a.Error = "The operator changed the wording."
	a, err = s.store.UpdateAgent(ctx, a, a.Revision)
	if err != nil {
		t.Fatal(err)
	}
	restart()
	s.provider.reconcileOnce(ctx)
	got, err := s.store.GetAgent(ctx, a.UID)
	if err != nil || got.Revision != a.Revision || got.Error != a.Error || got.Phase != "error" {
		t.Fatalf("terminal result changed after editing the message: %+v %v", got, err)
	}
	next, err := s.store.BeginAgentOperation(ctx, got.UID, got.Revision, "explicit-delete", "delete")
	if err != nil || next.ErrorCode != "" || next.Error != "" || !next.Unsent {
		t.Fatalf("explicit recovery: %+v %v", next, err)
	}
}

func TestPendingTaskUsesCode(t *testing.T) {
	m := providerRuntime{}
	a := store.Agent{Phase: "error", ErrorCode: "task_pending", Error: "updated wording"}
	if !m.pendingQuiet(a) {
		t.Fatal("pending task was not recognized")
	}
	a.ErrorCode = "other"
	a.Error = taskPendingError
	if m.pendingQuiet(a) {
		t.Fatal("an unrelated message suppressed the task check")
	}
}
