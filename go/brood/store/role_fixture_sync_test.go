package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

func TestLaterFixtureRelease(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	agent, err := s.GetAgentRole(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	agent.Prompt = "custom"
	if err = s.UpdateAgentRole(ctx, agent); err != nil {
		t.Fatal(err)
	}
	masterID, err := s.BuiltInMasterRoleID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`DELETE FROM agent_roles WHERE id=?`, masterID); err != nil {
		t.Fatal(err)
	}
	fixtures, err := readRoleFixtures("roles")
	if err != nil {
		t.Fatal(err)
	}
	next := fixtures["agent"]
	next.Name = "Renamed"
	next.Prompt = "fixture changed"
	next.Model = "updated-model"
	next.Permissions = []string{"agents"}
	fixtures["agent"] = next
	for range 2 {
		tx, err := s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err = applyRoleFixtures(ctx, tx, fixtures); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.GetAgentRole(ctx, agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Prompt != "custom" || r.Name != next.Name || r.Model != next.Model || !slices.Equal(r.Permissions, next.Permissions) {
		t.Fatalf("unexpected merged role: %+v", r)
	}
	roles, err := s.ListAgentRoles(ctx)
	if err != nil || len(roles) != 1 {
		t.Fatal("deleted role was recreated", err)
	}
}
