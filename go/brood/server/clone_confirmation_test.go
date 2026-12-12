package server

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/proxmox"
	"brood.dev/go/brood/proxy"
	"brood.dev/go/brood/store"
)

type clonePVE struct {
	proxmoxAPI
	clones  int
	uid     string
	refusal error
	waitCtx context.Context
	waits   int
	wait    func(string) error
}

func (p *clonePVE) NextID(context.Context) (int, error) { return 100 + p.clones, nil }
func (p *clonePVE) Clone(_ context.Context, _ proxmox.OwnedCT, spec proxmox.CTSpec) (string, error) {
	p.clones++
	p.uid = spec.Owner.ActorUID
	if p.refusal != nil {
		return "", p.refusal
	}
	return fmt.Sprintf("task-%d", p.clones), nil
}
func (p *clonePVE) WaitTask(ctx context.Context, id string) error {
	p.waits++
	p.waitCtx = ctx
	return p.wait(id)
}

func (p *clonePVE) TaskStopped(_ context.Context, id string) (bool, error) {
	err := p.wait(id)
	return err == nil || err == proxmox.ErrTaskFailed, err
}
func (p *clonePVE) InspectOwned(context.Context, proxmox.OwnedCT) (proxmox.CTConfig, error) {
	return proxmox.CTConfig{}, nil
}
func (p *clonePVE) Status(context.Context, int) (proxmox.CTStatus, error) {
	return proxmox.CTStatus{Status: "stopped"}, nil
}
func (p *clonePVE) Resize(context.Context, proxmox.OwnedCT, int, int) error { return nil }
func (p *clonePVE) Start(context.Context, proxmox.OwnedCT) (string, error)  { return "start-task", nil }

func cloneSetup(t *testing.T) (*Server, *clonePVE, store.Pool, string, func(), func(context.Context, string) error) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "db"))
	must(err)
	t.Cleanup(func() { st.Close() })
	s := &Server{store: st, app: app.NewService(st)}
	pve := &clonePVE{}
	restart := func() {
		m := &provider{server: s, registry: &proxmoxRegistry{publicOrigin: "https://test.invalid", relaySecret: strings.Repeat("a", 32), pools: map[string]proxmoxPool{"pool": {endpoint: "https://test.invalid", node: "node", resourcePool: "rp", storage: "disk", network: "net", runtime: &proxmoxRuntimeConfig{template: "local:base", digest: "sha256:" + strings.Repeat("a", 64), actors: 10, diskGiB: 10, cpuMillicores: 10000, memoryBytes: 1024 * mib}}}}}
		m.clients = map[string]proxmoxAPI{"pool": pve}
		m.hub = rolloutTestHub{}
		s.provider = m
	}
	restart()
	pool, err := s.provider.configuredPool("pool")
	must(err)
	pool.UID = "pool"
	pool, err = st.CreatePool(ctx, pool)
	must(err)
	must(st.CreateProject(ctx, store.Project{ID: "project", Name: "project"}))
	must(st.CreateUser(ctx, store.User{ID: "owner", Username: "owner"}))
	must(st.AddMember(ctx, "project", "owner"))
	must(st.CreateSwarm(ctx, store.Swarm{ID: "swarm", Name: "swarm", ProjectID: "project", OwnerID: "owner"}))
	id := store.NewID()
	_, err = st.CreateProjectImage(ctx, store.ProjectImage{ID: id, ProjectID: "project", PoolUID: pool.UID, CTID: 500, OwnerNonce: id, Snapshot: id, Playbook: "brood.yaml"})
	must(err)
	must(st.FinishProjectImage(ctx, id, "ready", ""))
	create := func(c context.Context, name string) error {
		op := workloadOperation{server: s, context: c, userID: "owner", swarm: app.Swarm{ID: "swarm", ProjectID: "project"}, pool: pool, name: name, action: "create"}
		return op.Apply()
	}
	return s, pve, pool, id, restart, create
}

// Ошибка: доказанный отказ до отправки навсегда блокирует образ.
// Гипотеза: стадия create без задачи не отличает отказ от потери ответа.
// Решение: закрываем только доказанно неотправленный клон, сохраняя бронь.
// Результат: исправлено, после отказа следующий клон проходит без повтора первого.
func TestCloneRefusal(t *testing.T) {
	ctx := context.Background()
	s, pve, _, _, restart, create := cloneSetup(t)
	pve.refusal = proxmox.ErrOwnership
	if err := create(ctx, "refused"); err != nil {
		t.Fatal(err)
	}
	uid := pve.uid
	restart()
	s.provider.reconcileOnce(ctx)
	pve.refusal = nil
	pve.wait = func(string) error { return nil }
	if err := create(ctx, "next"); err != nil || pve.clones != 2 {
		t.Fatalf("after refusal: clones=%d error=%v", pve.clones, err)
	}
	a, err := s.store.GetAgent(ctx, uid)
	if err != nil || a.Stage != "done" || a.Phase != "error" || a.UPID != "" || !strings.Contains(a.Error, "ownership") {
		t.Fatalf("unsettled refusal: %+v %v", a, err)
	}
	if err := create(ctx, "third"); err != nil || pve.clones != 3 {
		t.Fatalf("after success: clones=%d error=%v", pve.clones, err)
	}
}

// Ошибка: отмена ожидания открывала образ для второго клона.
// Гипотеза: до ожидания в базе нет задачи, после отмены её не проверяют.
// Решение: сохраняем задачу до ожидания и проверяем её до следующей брони.
// Результат: до подтверждения отправлен только первый клон, бронь второго свободна.
func TestCloneConfirmationAfterCancel(t *testing.T) {
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, pve, pool, id, restart, create := cloneSetup(t)
	st := s.store
	first, cancel := context.WithCancel(ctx)
	defer cancel()
	var task string
	pve.wait = func(upid string) error {
		task = upid
		a, err := st.GetAgent(ctx, pve.uid)
		must(err)
		if a.UPID != upid {
			t.Errorf("UPID before WaitTask = %q, want %q", a.UPID, upid)
		}
		cancel()
		<-pve.waitCtx.Done()
		return pve.waitCtx.Err()
	}
	must(create(first, "first"))
	if task == "" {
		t.Fatal("first clone was not polled")
	}
	restart()
	pve.wait = func(upid string) error {
		if upid != task {
			t.Errorf("unexpected task %s", upid)
		}
		return proxmox.ErrUncertain
	}
	if err := create(ctx, "second"); err == nil || pve.clones != 1 {
		t.Fatalf("before confirmation: clones=%d, error=%v", pve.clones, err)
	}
	if pve.waits != 1 {
		t.Errorf("waited %d times before reconcile", pve.waits)
	}
	rows, err := st.ListAgents(ctx, "")
	must(err)
	if len(rows) != 1 {
		t.Fatal("second reservation leaked")
	}
	confirmed := false
	pve.wait = func(upid string) error {
		if upid == task {
			confirmed = true
			return nil
		}
		if !confirmed {
			t.Error("premature clone")
		}
		return nil
	}
	must(create(ctx, "second"))
	if !confirmed || pve.clones != 2 {
		t.Fatalf("confirmed=%v clones=%d", confirmed, pve.clones)
	}

	// У обновляемого агента пока базовый шаблон, но занят целевой образ.
	a, err := st.ReserveAgent(ctx, store.Agent{UID: "old", Name: "old", SwarmID: "swarm", PoolUID: pool.UID, CTID: 300, OwnerNonce: "old", OperationID: "old", Resources: store.Resources{CPUMillicores: 1, MemoryBytes: 1, DiskBytes: 1}})
	must(err)
	a, err = st.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped")
	must(err)
	a, err = st.BeginAgentOperation(ctx, a.UID, a.Revision, "start", "start")
	must(err)
	a, err = st.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "start", "running")
	must(err)
	a, err = st.BeginImageRollout(ctx, a, id)
	must(err)
	pve.wait = func(string) error { return proxmox.ErrUncertain }
	if _, err = s.provider.cleanupAbsent(ctx, pve, a); err == nil || pve.clones != 2 {
		t.Fatalf("rollout bypassed pending clone: %v", err)
	}
	a, err = st.GetAgent(ctx, a.UID)
	must(err)
	if a.Stage != "stop" || a.Incarnation != 1 {
		t.Fatal("rollout advanced before confirmation")
	}
	pve.wait = func(upid string) error {
		if upid == "task-3" {
			return nil
		}
		return proxmox.ErrTaskFailed
	}
	next, err := s.provider.cleanupAbsent(ctx, pve, a)
	must(err)
	if next.Incarnation != 2 || next.Template.URI != store.ProjectImageURI(id) || pve.clones != 3 {
		t.Fatal("terminal failure blocked rollout")
	}
}

func TestCloneReconcile(t *testing.T) {
	ctx := context.Background()
	s, pve, _, _, restart, create := cloneSetup(t)
	pve.wait = func(string) error { return proxmox.ErrUncertain }
	if err := create(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	uid := pve.uid
	restart()
	s.provider.reconcileOnce(ctx)
	if err := create(ctx, "second"); err == nil || pve.clones != 1 {
		t.Fatalf("clone before confirmation: %v", err)
	}
	pve.wait = func(id string) error {
		if id != "task-1" {
			t.Fatalf("wrong task %s", id)
		}
		return nil
	}
	s.provider.reconcileOnce(ctx)
	a, err := s.store.GetAgent(ctx, uid)
	if err != nil || a.Stage != "start" || a.UPID != "start-task" {
		t.Fatalf("not reconciled: %+v %v", a, err)
	}
	pve.wait = func(id string) error {
		if id != "task-2" {
			t.Fatalf("re-read settled task %s", id)
		}
		return nil
	}
	if err := create(ctx, "second"); err != nil || pve.clones != 2 {
		t.Fatalf("clone after reconcile: %v", err)
	}
}

type absentClonePVE struct{ *clonePVE }

func (absentClonePVE) ConfirmAbsent(context.Context, int) error { return nil }
func (absentClonePVE) InspectOwned(context.Context, proxmox.OwnedCT) (proxmox.CTConfig, error) {
	return proxmox.CTConfig{}, proxmox.ErrOwnership
}

// Ошибка: потеря ответа Clone допускает удаление брони и остановку соседнего агента.
// Гипотеза: свободный номер не доказывает завершение, а reset проверяет образ слишком поздно.
// Решение: сохраняем бронь клона и проверяем целевой образ до намерения reset.
// Результат: исправлено, нет ни остановки, ни второго клона после перезапуска.
func TestUnknownCloneLifecycle(t *testing.T) {
	ctx := context.Background()
	for _, action := range []string{"delete", "reset", "rollout"} {
		t.Run(action, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			s, pve, pool, id, restart, create := cloneSetup(t)
			s.proxy = proxy.New(proxy.Config{})
			pve.refusal = proxmox.ErrUncertain
			must(create(ctx, "unknown"))
			restart()
			st := s.store
			a, err := st.GetAgent(ctx, pve.uid)
			must(err)
			op := workloadOperation{server: s, context: ctx, userID: "owner", swarm: app.Swarm{ID: "swarm", ProjectID: "project"}, pool: pool, action: action}
			running := &rolloutTestPVE{}
			if action == "delete" {
				s.provider.clients[pool.UID] = absentClonePVE{pve}
			} else {
				s.provider.clients[pool.UID] = running
				uri := store.ProjectImageURI(id)
				if action == "rollout" {
					op.action, op.rolloutImage, uri = "reset", id, "local:base"
				}
				a, err = st.ReserveAgent(ctx, store.Agent{UID: "old", Name: "old", SwarmID: "swarm", PoolUID: pool.UID, CTID: 300, OwnerNonce: "old", OperationID: "old", Template: store.TemplateSnapshot{URI: uri}, Resources: store.Resources{CPUMillicores: 1, MemoryBytes: 1, DiskBytes: 1}})
				must(err)
				a, err = st.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped")
				must(err)
				a, err = st.BeginAgentOperation(ctx, a.UID, a.Revision, "start", "start")
				must(err)
				a, err = st.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "start", "running")
				must(err)
			}
			op.actor, op.name = a, a.Name
			err = op.Apply()
			if !errors.Is(err, app.ErrConflict) || len(running.stops) != 0 {
				t.Errorf("unconfirmed clone: stops=%d error=%v", len(running.stops), err)
			}
			current, err := st.GetAgent(ctx, a.UID)
			must(err)
			if current.Revision != a.Revision {
				t.Errorf("agent changed to %s/%s", current.Stage, current.Phase)
			}
			restart()
			if err := create(ctx, "second"); err == nil || pve.clones != 1 {
				t.Fatalf("after restart: clones=%d error=%v", pve.clones, err)
			}
		})
	}
}

func TestCloneUnknownWithoutTask(t *testing.T) {
	ctx := context.Background()
	s, pve, pool, _, restart, create := cloneSetup(t)
	pve.refusal = fmt.Errorf("%w: lost response", proxmox.ErrUncertain)
	if err := create(ctx, "unknown"); err != nil {
		t.Fatal(err)
	}
	restart()
	s.provider.reconcileOnce(ctx)
	if err := create(ctx, "second"); err == nil || pve.clones != 1 {
		t.Fatalf("clone after lost response: %v", err)
	}
	id := store.NewID()
	_, err := s.store.CreateProjectImage(ctx, store.ProjectImage{ID: id, ProjectID: "project", PoolUID: pool.UID, CTID: 501, OwnerNonce: id, Snapshot: id, Playbook: "brood.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.FinishProjectImage(ctx, id, "ready", ""); err != nil {
		t.Fatal(err)
	}
	pve.refusal = nil
	pve.wait = func(string) error { return nil }
	if err := create(ctx, "second"); err != nil || pve.clones != 2 {
		t.Fatalf("different image blocked: %v", err)
	}
}

func TestResetCloneRefusal(t *testing.T) {
	ctx := context.Background()
	s, pve, pool, id, _, create := cloneSetup(t)
	a, err := s.store.ReserveAgent(ctx, store.Agent{UID: "old", Name: "old", SwarmID: "swarm", PoolUID: pool.UID, CTID: 300, OwnerNonce: "old", OperationID: "old", Template: store.TemplateSnapshot{URI: store.ProjectImageURI(id)}, Resources: store.Resources{CPUMillicores: 1, MemoryBytes: 1, DiskBytes: 1}})
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "create", "stopped")
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.store.BeginAgentOperation(ctx, a.UID, a.Revision, "reset", "reset")
	if err != nil {
		t.Fatal(err)
	}
	a, err = s.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, "stop", "stopped")
	if err != nil {
		t.Fatal(err)
	}
	pve.refusal = proxmox.ErrPermission
	next, err := s.provider.finishConfirmedCleanup(ctx, pve, a)
	if err != nil || next.Incarnation != 2 || next.Stage != "done" || next.Phase != "error" || next.OwnerNonce == a.OwnerNonce {
		t.Fatalf("reset refusal: %+v %v", next, err)
	}
	pve.refusal = nil
	pve.wait = func(string) error { return nil }
	if err := create(ctx, "next"); err != nil || pve.clones != 2 {
		t.Fatalf("reset blocked clone: %v", err)
	}
}

func TestCloneImageLookupRefusal(t *testing.T) {
	ctx := context.Background()
	s, pve, pool, _, restart, _ := cloneSetup(t)
	uri := store.ProjectImageURI(store.NewID())
	a, err := s.store.ReserveAgent(ctx, store.Agent{UID: "missing", Name: "missing", SwarmID: "swarm", PoolUID: pool.UID, CTID: 300, OwnerNonce: "missing", OperationID: "missing", Template: store.TemplateSnapshot{URI: uri}, Resources: store.Resources{CPUMillicores: 1, MemoryBytes: 1, DiskBytes: 1}})
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.provider.launch(ctx, pve, a)
	if err != nil || next.Stage != "done" || next.Phase != "error" || pve.clones != 0 {
		t.Fatalf("lookup refusal: %+v %v", next, err)
	}
	restart()
	if err := s.provider.awaitClones(ctx, pve, uri); err != nil {
		t.Fatal(err)
	}
}
