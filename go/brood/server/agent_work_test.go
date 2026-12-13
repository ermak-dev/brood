package server

import (
	"context"
	"strconv"
	"testing"
	"time"

	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

type workTestHub struct{ guestRelay }

func (workTestHub) Connected(string, int64) bool { return true }
func (workTestHub) CallSession(context.Context, string, int64, relay.SessionRequest) (relay.SessionResponse, error) {
	return relay.SessionResponse{OK: true, Text: `{"session":"busy","model":"live"}`}, nil
}

func TestAgentWorksFreshBypassesWarmCache(t *testing.T) {
	m := &provider{hub: workTestHub{}}
	a := store.Agent{UID: "agent", Phase: "running"}
	agents := []store.AgentListRow{{Agent: a}}
	m.works.put(a, agentWork{Activity: workFree, Model: "cached"})

	if got := m.agentWorks(t.Context(), agents, false)[a.UID]; got.Activity != workFree || got.Model != "cached" {
		t.Fatalf("expected cached free agent, got %+v", got)
	}
	if got := m.agentWorks(t.Context(), agents, true)[a.UID]; got.Activity != workBusy || got.Model != "live" {
		t.Fatalf("expected busy agent from relay, got %+v", got)
	}
}

// BUG: При частичном попадании в кеш две горутины пишут в одну карту.
// HYPOTHESIS: Основной цикл записывает кешированные ответы без блокировки.
// SOLUTION: Обе записи защищает один мьютекс.
// RESULT: FIXED — под -race проверяются и свежий ответ, и 29 кешированных.
// STATUS: FIXED
func TestAgentWorksPartialCache(t *testing.T) {
	m := &provider{hub: workTestHub{}}
	agents := make([]store.AgentListRow, 30)
	for i := range agents {
		a := store.Agent{UID: strconv.Itoa(i), Phase: "running"}
		agents[i] = store.AgentListRow{Agent: a}
		if i > 0 {
			m.works.put(a, agentWork{Model: "cached-" + a.UID})
		}
	}

	works := m.agentWorks(t.Context(), agents, false)
	if got := works[agents[0].UID].Model; got != "live" {
		t.Fatalf("first agent model = %q, want live", got)
	}
	for _, a := range agents[1:] {
		if got := works[a.UID].Model; got != "cached-"+a.UID {
			t.Errorf("agent %s: expected cached model, got %q", a.UID, got)
		}
	}
}

type gatedWorkHub struct {
	workTestHub
	started chan string
}

func (h gatedWorkHub) CallSession(ctx context.Context, uid string, _ int64, _ relay.SessionRequest) (relay.SessionResponse, error) {
	h.started <- uid
	<-ctx.Done()
	return relay.SessionResponse{OK: true, Text: `{"session":"busy","model":"live"}`}, nil
}

func TestAgentWorkCancellationStopsQueuedProbes(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	agents := make([]store.AgentListRow, agentWorkParallel+3)
	for i := range agents {
		agents[i].Agent = store.Agent{UID: strconv.Itoa(i), SwarmID: strconv.Itoa(i % 2), Phase: "running"}
	}
	hub := gatedWorkHub{started: make(chan string, len(agents))}
	m := &provider{hub: hub}
	done := make(chan struct{})
	go func() { defer close(done); m.agentWorks(ctx, agents, false) }()
	timeout := time.After(5 * time.Second)
	for range agentWorkParallel {
		select {
		case <-hub.started:
		case <-timeout:
			t.Fatal("probes did not start concurrently")
		}
	}
	cancel()
	select {
	case <-done:
	case <-timeout:
		t.Fatal("canceled probes did not finish")
	}
	if len(hub.started) != 0 {
		t.Error("queued probes ran after cancellation")
	}
	for _, a := range agents {
		if _, ok := m.works.get(a.Agent); ok {
			t.Fatal("a canceled probe populated the cache")
		}
	}
}

type noModelHub struct{ workTestHub }

func (noModelHub) CallSession(context.Context, string, int64, relay.SessionRequest) (relay.SessionResponse, error) {
	return relay.SessionResponse{OK: true, Text: `{"session":"busy"}`}, nil
}

func TestAgentWorkUsesEachSwarmRoleModel(t *testing.T) {
	m := &provider{hub: noModelHub{}}
	rows := []store.AgentListRow{
		{Agent: store.Agent{UID: "one", Name: "same", SwarmID: "a", Phase: "running", Incarnation: 2}, RoleModel: "first"},
		{Agent: store.Agent{UID: "two", Name: "same", SwarmID: "b", Phase: "running"}, RoleModel: "second"},
	}
	m.works.put(store.Agent{UID: "one", Incarnation: 1}, agentWork{Model: "retired"})
	works := m.agentWorks(t.Context(), rows, false)
	if works["one"].Model != "first" || works["two"].Model != "second" {
		t.Fatalf("role models: %+v", works)
	}
}
