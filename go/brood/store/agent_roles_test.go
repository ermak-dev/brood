package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// Инвариант роя (#342): агент видит только свой рой. Одинаковые имена в двух
// роях — два разных агента, LookupAgent по имени находит только своего.
func TestLookupAgentStaysInsideTheSwarm(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.CreateUser(ctx, User{ID: "owner", Username: "owner"}))
	for _, id := range []string{"project", "other"} {
		must(st.CreateProject(ctx, Project{ID: id, Name: id}))
		must(st.CreateSwarm(ctx, Swarm{ID: id, ProjectID: id, OwnerID: "owner", Name: "team"}))
	}
	_, err = st.CreatePool(ctx, Pool{UID: "pool", Name: "pool", Connection: "pool", Source: SourceSnapshot{ClusterIdentity: "c", Endpoint: "https://test.invalid", Node: "node", ResourcePool: "rp", Storage: "disk", Network: "net"}, Template: TemplateSnapshot{Profile: "base", URI: "local:base", Digest: "sha256:" + strings.Repeat("a", 64)}, State: "enabled", MaxActors: 10, Resources: Resources{10000, 10000, 10000}})
	must(err)
	for i, a := range []Agent{
		{UID: "master-a", SwarmID: "project", PoolUID: "pool"},
		{UID: "worker-a", SwarmID: "project", PoolUID: "pool"},
		{UID: "master-b", SwarmID: "other", PoolUID: "pool"},
	} {
		a.Name = a.UID[:len(a.UID)-2]
		a.CTID, a.OwnerNonce, a.OperationID = 300+i, a.UID, a.UID
		a.Resources = Resources{1, 1, 1}
		_, err := st.ReserveAgent(ctx, a)
		must(err)
	}
	a, err := st.LookupAgent(ctx, "project", "master")
	if err != nil || a.UID != "master-a" {
		t.Fatalf("project/master resolved to %q, %v", a.UID, err)
	}
	a, err = st.LookupAgent(ctx, "other", "master")
	if err != nil || a.UID != "master-b" {
		t.Fatalf("other/master resolved to %q, %v", a.UID, err)
	}
	if _, err := st.LookupAgent(ctx, "project", "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a missing agent must be ErrNotFound, got %v", err)
	}
	if _, err := st.LookupAgent(ctx, "other", "worker"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("worker belongs to project and must stay invisible to other, got %v", err)
	}
}

// Роли (#342): агент называет роль именем, как она в списке агентов; роль по
// умолчанию одна; роль, управляющая агентами, по умолчанию не бывает: её
// выбирает тот, кто добавляет агента.
func TestAgentRolesResolveByNameAndKeepManagementExplicit(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	roles, err := st.ListAgentRoles(ctx)
	must(err)
	var def, master AgentRole
	for _, role := range roles {
		switch role.Name {
		case "Агент":
			def = role
		case "Мастер":
			master = role
		}
	}
	if def.ID == "" || master.ID == "" || !def.Default || master.Default {
		t.Fatalf("seeded roles: %+v %+v", def, master)
	}
	if !master.ManagesAgents() || def.ManagesAgents() {
		t.Fatalf("only the master role manages agents: master=%v default=%v", master.ManagesAgents(), def.ManagesAgents())
	}
	for _, tc := range []struct{ selector, want string }{
		{"", def.ID},
		{def.ID, def.ID},
		{master.ID, master.ID},
		{"Мастер", master.ID},
		{"МАСТЕР", master.ID},
		{"агент", def.ID},
	} {
		role, err := st.ResolveAgentRole(ctx, tc.selector)
		if err != nil || role.ID != tc.want {
			t.Fatalf("ResolveAgentRole(%q) = %q, %v; want %q", tc.selector, role.ID, err, tc.want)
		}
	}
	if _, err := st.ResolveAgentRole(ctx, "no-such-role"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown role must be ErrNotFound, got %v", err)
	}
	_, err = st.CreateAgentRole(ctx, AgentRole{Name: "Мастер по умолчанию", Permissions: []string{"agents", "restart"}, Default: true})
	if !errors.Is(err, ErrInvalidAgentRole) {
		t.Fatalf("a managing role must not become the default, got %v", err)
	}
	// Роль по умолчанию можно сделать управляющей, только сняв с неё флаг: иначе
	// каждый новый агент получал бы власть над роями без чьего-либо решения.
	must(st.UpdateAgentRole(ctx, AgentRole{ID: def.ID, Name: def.Name, Prompt: def.Prompt, Model: def.Model, Permissions: []string{"agents", "tail:self"}, Default: true}))
	if err := st.UpdateAgentRole(ctx, AgentRole{ID: def.ID, Name: def.Name, Prompt: def.Prompt, Model: def.Model, Permissions: []string{"agents", "stop"}, Default: true}); !errors.Is(err, ErrInvalidAgentRole) {
		t.Fatalf("the default role must not gain management permissions, got %v", err)
	}
}

// Делегатор (#342): им может быть любой активный пользователь, не только
// администратор; исчезший делегатор делает резервирование невозможным, пока
// агент не пересоздадут.
func TestReserveAgentAcceptsAnyActiveDelegator(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(st.CreateUser(ctx, User{ID: "owner", Username: "owner"}))
	must(st.CreateUser(ctx, User{ID: "plain", Username: "plain"}))
	must(st.CreateProject(ctx, Project{ID: "project", Name: "project"}))
	must(st.CreateSwarm(ctx, Swarm{ID: "project", ProjectID: "project", OwnerID: "owner", Name: "team"}))
	_, err = st.CreatePool(ctx, Pool{UID: "pool", Name: "pool", Connection: "pool", Source: SourceSnapshot{ClusterIdentity: "c", Endpoint: "https://test.invalid", Node: "node", ResourcePool: "rp", Storage: "disk", Network: "net"}, Template: TemplateSnapshot{Profile: "base", URI: "local:base", Digest: "sha256:" + strings.Repeat("a", 64)}, State: "enabled", MaxActors: 10, Resources: Resources{10000, 10000, 10000}})
	must(err)
	master, err := st.ResolveAgentRole(ctx, "Мастер")
	must(err)
	reserve := func(name, delegator string) error {
		a := Agent{UID: "uid-" + name, Name: name, SwarmID: "project", PoolUID: "pool", CTID: 310, OwnerNonce: name, OperationID: name, Resources: Resources{1, 1, 1}, Role: master.ID, DelegatorID: delegator}
		_, err := st.ReserveAgent(ctx, a)
		return err
	}
	a, err := st.ReserveAgent(ctx, Agent{UID: "uid-second-master", Name: "second-master", SwarmID: "project", PoolUID: "pool", CTID: 311, OwnerNonce: "n", OperationID: "o", Resources: Resources{1, 1, 1}, Role: master.ID, DelegatorID: "plain", ParentUID: "uid-first"})
	if err != nil || a.Role != master.ID || a.DelegatorID != "plain" || a.ParentUID != "uid-first" {
		t.Fatalf("a plain user must be able to delegate to a master's child: %+v %v", a, err)
	}
	if err := reserve("gone", "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a gone delegator must refuse with ErrNotFound, got %v", err)
	}
	must(st.SetUserDisabled(ctx, "plain", true))
	if err := reserve("disabled", "plain"); err == nil {
		t.Fatal("a disabled delegator must refuse the reservation")
	}
}
