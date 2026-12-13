package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestAgentListRowsScopeAndOrder(t *testing.T) {
	ctx := t.Context()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	seedSwarm(t, st, "a", "b", "hidden")
	role, err := st.GetAgentRole(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", role.ID} {
		if name, err := st.AgentRoleName(ctx, id); err != nil || name != role.Name {
			t.Fatalf("role %q: %q, %v", id, name, err)
		}
	}
	if _, err := st.AgentRoleName(ctx, "absent"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing role: %v", err)
	}
	for i, id := range []string{"a2", "a1", "b1", "hidden1", "retired"} {
		sw := []string{"a", "a", "b", "hidden", "b"}[i]
		_, err := st.ReserveAgent(ctx, Agent{UID: id, Name: id, SwarmID: sw, PoolUID: "pool", CTID: 400 + i, OwnerNonce: id, OperationID: id, Resources: Resources{1, 1, 1}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.conn(ctx).ExecContext(ctx, `UPDATE agents SET phase='deleted' WHERE uid='retired'`); err != nil {
		t.Fatal(err)
	}
	if rows, err := st.AgentListRows(ctx, nil); err != nil || len(rows) != 0 {
		t.Fatalf("empty scope: %d, %v", len(rows), err)
	}
	rows, err := st.AgentListRows(ctx, []string{"b", "a"})
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows: %d, %v", len(rows), err)
	}
	for i, want := range []string{"b1", "a1", "a2"} {
		row := rows[i]
		if row.UID != want || row.RoleName != role.Name || row.RoleModel != role.Model || row.PoolName != "pool" || row.PoolNode != "node" || row.PoolState != "enabled" || row.Template.Profile != "base" {
			t.Errorf("row %d: %+v", i, row)
		}
	}
	pub, err := st.GetSwarmSSHPublicKey(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.conn(ctx).ExecContext(ctx, `DELETE FROM swarm_ssh_keys WHERE swarm_id='b'`); err != nil {
		t.Fatal(err)
	}
	summaries, err := st.SwarmSummaries(ctx, []string{"a", "b", "gone"})
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 2 || summaries["a"].PublicKey != pub || summaries["b"].PublicKey != "" || summaries["a"].OwnerUsername != "owner" || summaries["a"].AgentCount != 2 || summaries["b"].AgentCount != 1 {
		t.Fatalf("summaries: %+v", summaries)
	}
}
