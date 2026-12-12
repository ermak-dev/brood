package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestUnsentTransitionIsIndependentOfError(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a := runningSessionAgent(t, s, "agent")
	step := func(next Agent, err error) Agent {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		saved, err := s.GetAgent(ctx, next.UID)
		if err != nil || next.Unsent != saved.Unsent || next.ErrorCode != saved.ErrorCode || next.Error != saved.Error || next.Stage != saved.Stage {
			t.Fatalf("transition not persisted: %+v %+v %v", next, saved, err)
		}
		return saved
	}
	a = step(s.BeginAgentOperation(ctx, a.UID, a.Revision, "cleanup", "delete"))
	if !a.Unsent || a.Error != "" {
		t.Fatal("new stop is pending, not an error")
	}
	a.Error = "cannot inspect"
	a = step(s.UpdateAgent(ctx, a, a.Revision))
	if !a.Unsent {
		t.Fatal("diagnostic removed the unsent mark")
	}
	a = step(s.BindAgentTask(ctx, a.UID, a.Revision, a.OperationID, "stop", "task"))
	if a.Unsent {
		t.Fatal("bound stop is still pending submission")
	}
	a = step(s.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "stop", "stopped"))
	if !a.Unsent || a.Stage != "delete" || a.Error != "" {
		t.Fatal("missing new delete intent")
	}
	a.Unsent = false
	a.Error = "delete not requested: arbitrary message"
	a = step(s.UpdateAgent(ctx, a, a.Revision))
	if a.Unsent {
		t.Fatal("diagnostic authorized another delete")
	}
	a.Unsent = true
	if _, err := s.UpdateAgent(ctx, a, a.Revision); err == nil {
		t.Fatal("ordinary observation forged an unsent mark")
	}
	a = step(s.MarkAgentDeleteUnsent(ctx, a.UID, a.Revision, a.OperationID, AgentDiagnostic{Code: "permission", Message: "denied"}))
	if !a.Unsent || a.Error != "denied" {
		t.Fatal("lost pre-submission refusal")
	}
	a = step(s.ConfirmAgentDeleted(ctx, a.UID, a.Revision, a.OperationID))
	if a.Unsent || a.Error != "denied" {
		t.Fatal("deleted row must retain only the public diagnostic")
	}
}
