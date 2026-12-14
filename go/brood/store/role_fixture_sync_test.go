package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

// Новые специализации доступны по имени, но не дают полномочий мастера.
func TestStarterSpecialists(t *testing.T) {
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
	prompts := map[string]string{agent.Prompt: agent.Name}
	for _, name := range []string{"Исследователь", "Проверяющий", "Критик"} {
		role, err := s.ResolveAgentRole(ctx, name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if role.Default || role.ManagesAgents() || !slices.Equal(role.Permissions, agent.Permissions) {
			t.Errorf("unexpected access for %s: %v", name, role.Permissions)
		}
		if role.Prompt == "" || prompts[role.Prompt] != "" {
			t.Errorf("%s lacks a distinct assignment", name)
		}
		prompts[role.Prompt] = name
	}
}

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
	if err = s.DeleteAgentRole(ctx, masterID); err != nil {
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
	if err != nil || len(roles) != len(fixtures)-1 || slices.ContainsFunc(roles, func(r AgentRole) bool { return r.Name == "Мастер" }) {
		t.Fatal("deleted role was recreated or another role lost", err)
	}
}
