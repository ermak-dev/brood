package server

import (
	"encoding/json"
	"strings"
	"testing"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/store"
)

func TestAssignmentLifecycle(t *testing.T) {
	ctx := t.Context()
	s, _, pool, _, _, _ := cloneSetup(t)
	reserve := func(name string, id int) store.Agent {
		a, err := s.store.ReserveAgent(ctx, store.Agent{UID: name, Name: name, CTID: id, SwarmID: "swarm", PoolUID: pool.UID, OwnerNonce: name, OperationID: name, Resources: store.Resources{CPUMillicores: 1, MemoryBytes: 1, DiskBytes: 1}})
		if err != nil {
			t.Fatal(err)
		}
		a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped")
		if err != nil {
			t.Fatal(err)
		}
		a, err = s.store.BeginAgentOperation(ctx, a.UID, a.Revision, name+"-start", "start")
		if err != nil {
			t.Fatal(err)
		}
		a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "start", "running")
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	member := reserve("member", 201)
	peer := reserve("peer", 202)
	parse := func(name, raw string) command.Invocation {
		t.Helper()
		inv, err := command.ParseTool(name, []byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return inv
	}
	op := func(inv command.Invocation) (command.Result, error) {
		return s.executeOperatorCommand(ctx, "owner", "swarm", "", inv)
	}
	assign := parse("assign", `{"to":"member","subject":"Review","body":"Check version 1"}`)
	s.provider.works.put(member, agentWork{Activity: workFree})
	for _, status := range []string{`{"session":"busy"}`, `{"session":"idle","workspace":"nonempty","clone":"unknown"}`, `{"session":"idle","clone":"git"}`} {
		s.provider.hub = rosterStatusHub{text: status}
		if _, err := op(assign); err == nil {
			t.Fatalf("assigned despite %s", status)
		}
	}
	s.provider.hub = rosterStatusHub{text: `{"session":"idle","workspace":"empty","clone":"none"}`}
	var limit int64
	if err := s.store.SetProjectBudget(ctx, "project", &limit); err != nil {
		t.Fatal(err)
	}
	if _, err := op(assign); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal("exhausted project accepted assignment", err)
	}
	if err := s.store.SetProjectBudget(ctx, "project", nil); err != nil {
		t.Fatal(err)
	}
	result, err := op(assign)
	if err != nil || !strings.Contains(string(result.Data), `"state":"assigned"`) || !strings.Contains(result.Text, "saved") {
		t.Fatal(result, err)
	}
	rows, err := s.store.AgentListRows(ctx, []string{"swarm"})
	if err != nil {
		t.Fatal(err)
	}
	s.provider.works.put(member, agentWork{Activity: workFree})
	if w := s.provider.agentWorks(ctx, rows, false)[member.UID]; w.Activity == workFree {
		t.Fatal("active assignment masked by cache")
	}
	if _, err = op(assign); err == nil {
		t.Fatal("concurrent assignment")
	}
	report, err := command.ParseCLI([]string{"report", "1", "verified"})
	if err != nil {
		t.Fatal(err)
	}
	if r := s.provider.handleActorCommand(ctx, member, parse("report", `{"number":1,"result":"verified","artifact_version_id":"missing"}`)); r.OK {
		t.Fatal("unknown artifact accepted")
	}
	if r := s.provider.handleActorCommand(ctx, member, assign); r.OK {
		t.Fatal("delegation without permission")
	}
	if _, err := s.executeOperatorCommand(ctx, "unknown", "swarm", "", parse("assignments", `{}`)); err == nil {
		t.Fatal("assignment list leaked")
	}

	if r := s.provider.handleActorCommand(ctx, peer, report); r.OK {
		t.Fatal("peer reported")
	}
	stale := member
	stale.Incarnation++
	if r := s.provider.handleActorCommand(ctx, stale, report); r.OK {
		t.Fatal("stale agent reported")
	}
	for _, inv := range []command.Invocation{parse("accept", `{"number":1}`), parse("block", `{"number":1,"reason":"need input"}`), parse("accept", `{"number":1}`), report} {
		if r := s.provider.handleActorCommand(ctx, member, inv); !r.OK {
			t.Fatal(inv.Name, r)
		}
	}
	if r := s.provider.handleActorCommand(ctx, member, report); r.OK {
		t.Fatal("rewrote completed assignment")
	}
	result, err = op(parse("assignments", `{}`))
	if err != nil || !json.Valid(result.Data) || !strings.Contains(string(result.Data), `"result":"verified"`) {
		t.Fatal(result, err)
	}
	if _, err = op(parse("assign", `{"to":"peer","subject":"Follow-up","parent":1}`)); err == nil {
		t.Fatal("closed parent accepted")
	}
	if _, err = op(assign); err != nil {
		t.Fatal(err)
	}
	if _, err = op(parse("cancel", `{"number":2}`)); err != nil {
		t.Fatal(err)
	}
}
