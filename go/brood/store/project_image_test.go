package store

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestImageRolloutCandidates(t *testing.T) {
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
	for _, id := range []string{"pool", "elsewhere"} {
		_, err := st.CreatePool(ctx, Pool{UID: id, Name: id, Connection: id, Source: SourceSnapshot{ClusterIdentity: id, Endpoint: "https://test.invalid", Node: "node", ResourcePool: "reserved", Storage: "disk", Network: "net"}, Template: TemplateSnapshot{Profile: "base", URI: "local:base", Digest: "sha256:" + strings.Repeat("a", 64)}, State: "enabled", MaxActors: 10, Resources: Resources{10000, 10000, 10000}})
		must(err)
	}
	image := func(id string) {
		_, err := st.CreateProjectImage(ctx, ProjectImage{ID: id, ProjectID: "project", PoolUID: "pool", CTID: 100, OwnerNonce: id, Snapshot: id, Playbook: "brood.yaml"})
		must(err)
	}
	image("old")
	must(st.FinishProjectImage(ctx, "old", "ready", ""))
	image("new")
	for i, a := range []Agent{
		{UID: "base", SwarmID: "project", PoolUID: "pool"},
		{UID: "outdated", SwarmID: "project", PoolUID: "pool", Template: TemplateSnapshot{URI: ProjectImageURI("old")}},
		{UID: "current", SwarmID: "project", PoolUID: "pool", Template: TemplateSnapshot{URI: ProjectImageURI("new")}},
		{UID: "other-project", SwarmID: "other", PoolUID: "pool"},
		{UID: "other-pool", SwarmID: "project", PoolUID: "elsewhere"},
		{UID: "removed", SwarmID: "project", PoolUID: "pool"},
	} {
		a.CTID = 200 + i
		a.Name = a.UID
		a.OwnerNonce = a.UID
		a.OperationID = a.UID
		a.Resources = Resources{1, 1, 1}
		_, err := st.ReserveAgent(ctx, a)
		must(err)
	}
	_, err = st.conn(ctx).ExecContext(ctx, `UPDATE agents SET phase='deleted',desired='deleted' WHERE uid='removed'`)
	must(err)
	check := func(image string, want ...string) {
		t.Helper()
		agents, err := st.ImageRolloutCandidates(ctx, image)
		must(err)
		var ids []string
		for _, a := range agents {
			ids = append(ids, a.UID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("image %s: got %v, want %v", image, ids, want)
		}
	}
	check("new")
	must(st.FinishProjectImage(ctx, "new", "ready", ""))
	check("new", "base", "outdated")
	check("old")
	image("failed")
	must(st.FinishProjectImage(ctx, "failed", "failed", "build failed"))
	check("failed")
	check("new", "base", "outdated")
	// Привязка меняется только после подтверждённого удаления старой CT.
	_, err = st.conn(ctx).ExecContext(ctx, `UPDATE agents SET phase='running',desired='running',stage='done' WHERE uid IN ('base','outdated','other-pool','other-project')`)
	must(err)
	for _, id := range []string{"other-pool", "other-project", "base", "outdated"} {
		a, err := st.GetAgent(ctx, id)
		must(err)
		if _, err := st.BeginImageRollout(ctx, a, "old"); err == nil {
			t.Fatal("retired release admitted")
		}
		next, err := st.BeginImageRollout(ctx, a, "new")
		if strings.HasPrefix(id, "other-") {
			if err == nil {
				t.Fatal("foreign release admitted")
			}
			continue
		}
		must(err)
		if next.Template.URI != a.Template.URI || next.Stage != "stop" {
			t.Fatal(next)
		}
		next, err = st.ConfirmAgentStage(ctx, id, next.Revision, next.OperationID, "stop", "stopped")
		must(err)
		next, err = st.ConfirmAgentReset(ctx, id, next.Revision, next.OperationID, "fresh")
		must(err)
		if next.Template.URI != ProjectImageURI("new") || next.UID != a.UID || next.CTID != a.CTID || next.Incarnation != a.Incarnation+1 {
			t.Fatal(next)
		}
	}
}
