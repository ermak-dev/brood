package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

func TestSwarmRecoveryAfterMasterReplacement(t *testing.T) {
	ctx := t.Context()
	s, _, pool, _, restart, _ := cloneSetup(t)
	role, err := s.store.BuiltInMasterRoleID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	must := func(a store.Agent, err error) store.Agent {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	start := func(a store.Agent) store.Agent {
		a = must(s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped"))
		a = must(s.store.BeginAgentOperation(ctx, a.UID, a.Revision, store.NewID(), "start"))
		return must(s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "start", "running"))
	}
	create := func(name, r string, id int) store.Agent {
		return start(must(s.store.ReserveAgent(ctx, store.Agent{UID: store.NewID(), Name: name, Role: r, DelegatorID: "owner", CTID: id, SwarmID: "swarm", PoolUID: pool.UID, OwnerNonce: store.NewID(), OperationID: store.NewID(), Resources: store.Resources{CPUMillicores: 1, MemoryBytes: 1, DiskBytes: 1}})))
	}
	s.provider.hub = rosterStatusHub{text: `{"session":"idle","workspace":"empty","clone":"none"}`}
	master := create("master", role, 201)
	agent := create("reviewer", "", 202)
	call := func(a store.Agent, tool, args string) relay.SwarmResponse {
		t.Helper()
		res := s.provider.handleSwarmRequest(ctx, a.UID, a.Incarnation, relay.SwarmRequest{Tool: tool, Arguments: json.RawMessage(args)})
		if !res.OK {
			t.Fatalf("%s: %s", tool, res.Text)
		}
		return res
	}
	call(master, "memory_put", `{"name":"criteria","base":0,"body":"Check compatibility"}`)
	call(master, "assign", `{"to":"reviewer","subject":"Review release"}`)
	call(agent, "block", `{"number":1,"reason":"Need baseline"}`)
	old := master
	master = must(s.store.BeginAgentOperation(ctx, master.UID, master.Revision, "replace", "reset"))
	master = must(s.store.ConfirmAgentStage(ctx, master.UID, master.Revision, "replace", "stop", "stopped"))
	master = start(must(s.store.ConfirmAgentReset(ctx, master.UID, master.Revision, "replace", store.NewID())))
	restart()
	if r := s.provider.handleSwarmRequest(ctx, old.UID, old.Incarnation, relay.SwarmRequest{Tool: "assignments", Arguments: json.RawMessage(`{}`)}); r.OK {
		t.Fatal("retired master retained access")
	}
	if got := call(master, "assignments", `{"active":true}`); !strings.Contains(string(got.Data), "Need baseline") {
		t.Fatal(got)
	}
	if got := call(master, "memory_get", `{"name":"criteria"}`); !strings.Contains(string(got.Data), "Check compatibility") {
		t.Fatal(got)
	}
	call(agent, "accept", `{"number":1}`)
	v, err := s.store.PublishArtifact(ctx, "swarm", "report", "text/plain", []byte("verified"))
	if err != nil {
		t.Fatal(err)
	}
	call(agent, "report", fmt.Sprintf(`{"number":1,"result":"reviewed","artifact_version_id":%q}`, v.ID))
	if got := call(master, "assignments", `{}`); !strings.Contains(string(got.Data), v.ID) {
		t.Fatal(got)
	}
	call(master, "send", fmt.Sprintf(`{"to":"operator","message":"Review ready","artifact_version_id":%q}`, v.ID))
	items, err := s.store.ListInbox(ctx, "owner", 0)
	if err != nil || len(items) != 1 || items[0].ArtifactVersionID != v.ID || items[0].Generation != master.Incarnation {
		t.Fatal(items, err)
	}
}
