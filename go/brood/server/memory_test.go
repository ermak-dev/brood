package server

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/store"
)

// FEATURE: происхождение записи определяется сервером.
// SPEC: независимый агент оставляет проверку, но не переписывает результат.
func TestMemoryAuthority(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, err := range []error{st.CreateUser(ctx, store.User{ID: "u", Username: "owner"}), st.CreateProject(ctx, store.Project{ID: "p", Name: "example"}), st.CreateSwarm(ctx, store.Swarm{ID: "s", Name: "team", OwnerID: "u", ProjectID: "p"})} {
		if err != nil {
			t.Fatal(err)
		}
	}
	srv := &Server{store: st}
	p := provider{server: srv}
	parse := func(tool, args string) command.Invocation {
		t.Helper()
		inv, err := command.ParseTool(tool, []byte(args))
		if err != nil {
			t.Fatal(err)
		}
		return inv
	}
	put := parse("memory_put", `{"name":"result","base":0,"body":"build 7"}`)
	result, err := srv.executeOperatorCommand(ctx, "u", "s", "", put)
	if err != nil || !strings.Contains(string(result.Data), "operator: owner") {
		t.Fatal(result, err)
	}
	role, err := st.ResolveAgentRole(ctx, "Проверяющий")
	if err != nil {
		t.Fatal(err)
	}
	agent := store.Agent{SwarmID: "s", Name: "alice", Role: role.ID}
	if r := p.handleActorCommand(ctx, agent, put); r.OK || !strings.Contains(r.Text, "does not allow") {
		t.Fatal(r)
	}
	check := parse("memory_check", `{"name":"result","version":1,"method":"run","outcome":"contradicted","evidence":"exit 1"}`)
	if r := p.handleActorCommand(ctx, agent, check); !r.OK {
		t.Fatal(r)
	}
	r := p.handleActorCommand(ctx, agent, parse("memory_get", `{"name":"result"}`))
	var entry store.MemoryEntry
	if !r.OK || json.Unmarshal(r.Data, &entry) != nil || len(entry.Checks) != 1 || entry.Checks[0].Source != "agent" || entry.Checks[0].Author != "alice" {
		t.Fatal(r)
	}
}
