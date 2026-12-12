package server

import (
	"context"
	"strconv"
	"testing"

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
	agents := []store.Agent{a}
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
	agents := make([]store.Agent, 30)
	for i := range agents {
		a := store.Agent{UID: strconv.Itoa(i), Phase: "running"}
		agents[i] = a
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
