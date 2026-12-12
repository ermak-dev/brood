package server

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/proxmox"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/proxy"
	"brood.dev/go/brood/store"
)

func TestImageRolloutPolicy(t *testing.T) {
	for _, tc := range []struct {
		q           string
		keep, valid bool
	}{{"", false, true}, {"keep_agents=true", true, true}, {"keep_agents=false", false, true}, {"keep_agents=", false, false}, {"keep_agents=no", false, false}, {"keep_agents=false&keep_agents=true", false, false}} {
		q, _ := url.ParseQuery(tc.q)
		got, err := keepImageAgents(q)
		if got != tc.keep || (err == nil) != tc.valid {
			t.Fatal(tc, got, err)
		}
	}
	for _, tc := range []struct {
		session, workspace string
		ok                 bool
	}{{"idle", "clean", true}, {"busy", "clean", false}, {"idle", "", false}, {"idle", "unpushed", false}, {"idle", "dirty", false}, {"unknown", "clean", false}} {
		err := rolloutProof(relay.AgentStatus{Session: tc.session, RolloutWorkspace: tc.workspace})
		if (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
	}
}

type rolloutTestPVE struct {
	proxmoxAPI
	stops []proxmox.OwnedCT
}

func (p *rolloutTestPVE) InspectOwned(_ context.Context, a proxmox.OwnedCT) (proxmox.CTConfig, error) {
	if a.Owner.ActorUID == "unowned" {
		return proxmox.CTConfig{}, proxmox.ErrOwnership
	}
	return proxmox.CTConfig{}, nil
}
func (*rolloutTestPVE) ConfirmAbsent(context.Context, int) error { return errors.New("present") }
func (*rolloutTestPVE) Status(context.Context, int) (proxmox.CTStatus, error) {
	return proxmox.CTStatus{Status: "running"}, nil
}
func (p *rolloutTestPVE) Stop(_ context.Context, a proxmox.OwnedCT) (string, error) {
	p.stops = append(p.stops, a)
	return "stop-task", nil
}

type rolloutTestHub struct{ guestRelay }

func (rolloutTestHub) Connected(string, int64) bool { return true }
func (rolloutTestHub) Disconnect(string, int64)     {}
func (rolloutTestHub) CallSession(_ context.Context, uid string, _ int64, r relay.SessionRequest) (relay.SessionResponse, error) {
	if string(r.Arguments) != `{"rollout":true}` {
		return relay.SessionResponse{}, errors.New("missing preflight")
	}
	workspace := "clean"
	if uid == "dirty" {
		workspace = "dirty"
	}
	return relay.SessionResponse{OK: true, Text: `{"session":"idle","rollout_workspace":"` + workspace + `"}`}, nil
}

func TestReadyBuildAdmitsOnlySafeResets(t *testing.T) {
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "db"))
	must(err)
	defer st.Close()
	s := &Server{store: st, app: app.NewService(st), proxy: proxy.New(proxy.Config{})}
	m := &provider{server: s, registry: &proxmoxRegistry{publicOrigin: "https://test.invalid", relaySecret: strings.Repeat("a", 32), pools: map[string]proxmoxPool{"pool": {endpoint: "https://test.invalid", node: "node", resourcePool: "rp", storage: "disk", network: "net", runtime: &proxmoxRuntimeConfig{template: "local:base", digest: "sha256:" + strings.Repeat("a", 64), actors: 10, diskGiB: 10, cpuMillicores: 10000, memoryBytes: 1024 * mib}}}}}
	s.provider = m
	p, err := m.configuredPool("pool")
	must(err)
	p.UID = "pool"
	p, err = st.CreatePool(ctx, p)
	must(err)
	pve := &rolloutTestPVE{}
	m.clients = map[string]proxmoxAPI{"pool": pve}
	m.hub = rolloutTestHub{}
	must(st.CreateProject(ctx, store.Project{ID: "project", Name: "project"}))
	for _, u := range []string{"owner", "other"} {
		must(st.CreateUser(ctx, store.User{ID: u, Username: u}))
		must(st.AddMember(ctx, "project", u))
		must(st.CreateSwarm(ctx, store.Swarm{ID: u, Name: u, ProjectID: "project", OwnerID: u}))
	}
	var want proxmox.OwnedCT
	for i, id := range []string{"safe", "dirty", "other", "reserved", "unowned", "terminal"} {
		sw := "owner"
		if id == "other" {
			sw = id
		}
		a, err := st.ReserveAgent(ctx, store.Agent{UID: id, Name: id, CTID: 100 + i, SwarmID: sw, PoolUID: p.UID, OwnerNonce: id, OperationID: id, Resources: store.Resources{CPUMillicores: 1, MemoryBytes: 1, DiskBytes: 1}})
		must(err)
		a, err = st.ConfirmAgentStage(ctx, id, a.Revision, a.OperationID, "create", "stopped")
		must(err)
		a, err = st.BeginAgentOperation(ctx, id, a.Revision, "start", "start")
		must(err)
		a, err = st.ConfirmAgentStage(ctx, id, a.Revision, a.OperationID, "start", "running")
		must(err)
		if id == "safe" {
			want = ownedCT(a)
		}
		if id == "reserved" {
			_, err = st.AcquireOwnerActorOperation(ctx, a, "op", "owner", "slash", func(context.Context) error { return nil })
			must(err)
		}
		if id == "terminal" {
			target := proxy.Target{UID: id, Generation: a.Incarnation}
			m.openTerminals.Store(&target, true)
		}
	}
	for _, keep := range []bool{true, false} {
		id := store.NewID()
		im, err := st.CreateProjectImage(ctx, store.ProjectImage{ID: id, ProjectID: "project", PoolUID: p.UID, CTID: 500, OwnerNonce: id, Snapshot: id, Playbook: "brood.yaml"})
		must(err)
		b := imageBuild{image: im, store: st, onReady: s.rolloutAfterBuild("owner", im, keep)}
		b.publishReady(ctx)
		im, err = st.ProjectImageByID(ctx, id)
		must(err)
		if im.State != "ready" {
			t.Fatal(im)
		}
		if keep {
			if im.Rollout.State != "disabled" {
				t.Fatalf("keep: %+v", im.Rollout)
			}
			if len(pve.stops) != 0 {
				t.Fatal(pve.stops)
			}
			continue
		}
		if im.Rollout.State != "partial" || im.Rollout.Requested != 1 || im.Rollout.Skipped != 5 || im.Rollout.Unconfirmed != 0 {
			t.Fatalf("rollout: %+v", im.Rollout)
		}
		if !slices.Equal(pve.stops, []proxmox.OwnedCT{want}) {
			t.Fatalf("stops: %v, log: %s", pve.stops, im.Log)
		}
		for _, reason := range []string{"reset requested", "unsaved files", "restart or slash", "terminal", "swarm unavailable", "Proxmox no longer matches"} {
			if !strings.Contains(im.Log, reason) {
				t.Fatal(im.Log)
			}
		}
	}
}
