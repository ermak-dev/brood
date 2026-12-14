package server

import (
	"context"
	"errors"
	"testing"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

type sessionProbe struct {
	online bool
	calls  int
	send   func(context.Context, string, int64, relay.SessionRequest) (relay.SessionResponse, error)
}

func (p *sessionProbe) Connected(string, int64) bool { return p.online }
func (p *sessionProbe) CallSession(ctx context.Context, id string, generation int64, request relay.SessionRequest) (relay.SessionResponse, error) {
	p.calls++
	return p.send(ctx, id, generation, request)
}

func TestGuestSessionReservation(t *testing.T) {
	s, _, pool, _, _, _ := cloneSetup(t)
	st := s.store
	must := func(a store.Agent, err error) store.Agent {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := must(st.ReserveAgent(t.Context(), store.Agent{UID: "uid", Name: "member", CTID: 201, SwarmID: "swarm", PoolUID: pool.UID, OwnerNonce: "nonce", OperationID: "create", Resources: store.Resources{CPUMillicores: 1, MemoryBytes: 1, DiskBytes: 1}}))
	a = must(st.ConfirmAgentStage(t.Context(), a.UID, a.Revision, a.OperationID, "create", "stopped"))
	a = must(st.BeginAgentOperation(t.Context(), a.UID, a.Revision, "start", "start"))
	a = must(st.ConfirmAgentStage(t.Context(), a.UID, a.Revision, a.OperationID, "start", "running"))
	for _, tool := range []string{"restart", "fresh"} {
		t.Run(tool, func(t *testing.T) { checkSessionReservation(t, st, a, tool) })
	}
}

func checkSessionReservation(t *testing.T, st *store.Store, a store.Agent, tool string) {
	for _, scenario := range []string{"offline", "denied", "confirmed", "unknown", "lost", "unsupported"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			probe := &sessionProbe{online: scenario != "offline"}
			probe.send = func(ctx context.Context, uid string, generation int64, r relay.SessionRequest) (relay.SessionResponse, error) {
				op, err := st.CurrentActorOperation(ctx, uid)
				if err != nil || op.Operation != "restart" || uid != a.UID || generation != a.Incarnation || r.Operation != tool || r.Caller != "caller" {
					t.Fatalf("invalid dispatch: %+v %v", op, err)
				}
				if scenario == "unsupported" {
					return relay.SessionResponse{Outcome: "unsupported", Text: "unsupported session operation"}, nil
				}
				if scenario == "lost" {
					cancel()
					return relay.SessionResponse{}, ctx.Err()
				}
				if scenario == "unknown" {
					return relay.SessionResponse{Outcome: "unknown"}, nil
				}
				return relay.SessionResponse{OK: true, Text: `{"ok":true}`}, nil
			}
			calls := guestSessions{store: st, hub: probe, effects: &keyedGates{}}
			authorize := func() error {
				if scenario == "denied" {
					return errors.New("revoked")
				}
				return nil
			}
			out, err := calls.call(ctx, a, "caller", command.Invocation{Name: tool}, authorize, nil)
			if (scenario == "confirmed") != (err == nil) {
				t.Fatalf("result: %+v %v", out, err)
			}
			if (scenario == "unknown" || scenario == "lost") != (out.Outcome == "unconfirmed") {
				t.Fatal(out)
			}
			want := 1
			if scenario == "offline" || scenario == "denied" {
				want = 0
			}
			if scenario == "unsupported" && tool == "fresh" && command.PublicReason(err) == "" {
				t.Fatal("missing upgrade instructions for old guest")
			}
			if probe.calls != want {
				t.Fatalf("calls %d, want %d", probe.calls, want)
			}
			if _, err := st.CurrentActorOperation(t.Context(), a.UID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("stale reservation: %v", err)
			}
		})
	}
}

// FEATURE: Независимый диалог (#412).
// SPEC: Отдельное право управления, область одного роя и обязательное имя.
func TestFreshCommand(t *testing.T) {
	spec, ok := command.Lookup("fresh")
	if !ok || !spec.Guest || spec.ReadOnly || !command.NeedsSwarm("fresh") {
		t.Fatal("fresh is not a swarm mutation in the guest catalog")
	}
	if !(store.AgentRole{Permissions: []string{"fresh"}}).ManagesAgents() {
		t.Fatal("fresh must not be a default permission")
	}
	for _, bad := range []string{`{}`, `{"name":""}`, `{"name":"peer","resume":true}`} {
		if _, err := command.ParseTool("fresh", []byte(bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	inv, err := command.ParseTool("fresh", []byte(`{"name":"peer"}`))
	if err != nil {
		t.Fatal(err)
	}
	if name, mutate, err := sessionCommandTarget(inv, "self"); name != "peer" || !mutate || err != nil {
		t.Fatalf("target %q, mutate %v: %v", name, mutate, err)
	}
}
