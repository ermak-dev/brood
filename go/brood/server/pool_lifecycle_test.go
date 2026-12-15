package server

import (
	"bytes"
	"context"
	"encoding/pem"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/auth"
	"brood.dev/go/brood/proxmox"
	"brood.dev/go/brood/store"
)

func otherPool(t *testing.T, s *Server, name string) (store.Pool, *clonePVE) {
	t.Helper()
	ctx := context.Background()
	m := s.provider
	cfg := m.registry.pools["pool"]
	cfg.caPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte(name)}))
	cfg.resourcePool = name
	m.registry.pools[name] = cfg
	pool, err := m.configuredPool(name)
	if err != nil {
		t.Fatal(err)
	}
	pool.UID = name
	pool, err = s.store.CreatePool(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	pve := &clonePVE{wait: func(string) error { return nil }}
	m.clients[name] = pve
	if err = s.store.CreateProject(ctx, store.Project{ID: name, Name: name}); err != nil {
		t.Fatal(err)
	}
	if err = s.store.AddMember(ctx, name, "owner"); err != nil {
		t.Fatal(err)
	}
	if err = s.store.CreateSwarm(ctx, store.Swarm{ID: name, Name: name, ProjectID: name, OwnerID: "owner"}); err != nil {
		t.Fatal(err)
	}
	id := store.NewID()
	if _, err = s.store.CreateProjectImage(ctx, store.ProjectImage{ID: id, ProjectID: name, PoolUID: name, CTID: 550, OwnerNonce: id, Snapshot: id, Playbook: "brood.yaml"}); err != nil {
		t.Fatal(err)
	}
	if err = s.store.FinishProjectImage(ctx, id, "ready", ""); err != nil {
		t.Fatal(err)
	}
	return pool, pve
}

func admitClone(ctx context.Context, s *Server, pool store.Pool, project, swarm, name string) error {
	op := &workloadOperation{server: s, context: ctx, userID: "owner", swarm: app.Swarm{ID: swarm, ProjectID: project}, pool: pool, name: name, action: "create"}
	return s.admitWorkload(ctx, "owner", swarm, op)
}

func TestIndependentPoolProgress(t *testing.T) {
	for _, background := range []bool{false, true} {
		name := "admission"
		if background {
			name = "reconcile"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s, pve, pool, _, _, create := cloneSetup(t)
			other, fast := otherPool(t, s, "independent")
			if background {
				pve.wait = func(string) error { return proxmox.ErrUncertain }
				if err := create(ctx, "first"); err != nil {
					t.Fatal(err)
				}
			}
			started, release := make(chan struct{}), make(chan struct{})
			pve.wait = func(string) error { close(started); <-release; return proxmox.ErrUncertain }
			slow := make(chan error, 1)
			go func() {
				if background {
					s.provider.reconcileOnce(ctx)
					slow <- nil
				} else {
					slow <- admitClone(ctx, s, pool, "project", "swarm", "first")
				}
			}()
			select {
			case <-started:
			case err := <-slow:
				t.Fatalf("slow operation returned before waiting: %v", err)
			case <-time.After(3 * time.Second):
				close(release)
				t.Fatal("slow operation never reached Proxmox")
			}
			done := make(chan error, 1)
			go func() { done <- admitClone(ctx, s, other, "independent", "independent", "second") }()
			select {
			case err := <-done:
				if err != nil || fast.clones != 1 {
					t.Errorf("independent pool: %v, clones=%d", err, fast.clones)
				}
			case <-time.After(time.Second):
				t.Error("independent pool blocked by first pool")
				cancel()
				close(release)
				<-done
				<-slow
				return
			}
			close(release)
			if err := <-slow; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPoolAndAllocationExclusion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &provider{}
		held, err := m.enterLifecycle(t.Context(), "a", "cluster")
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ pool, cluster string }{{"a", ""}, {"b", "cluster"}} {
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() {
				leave, err := m.enterLifecycle(ctx, tc.pool, tc.cluster)
				if err == nil {
					leave()
				}
				done <- err
			}()
			synctest.Wait()
			select {
			case <-done:
				t.Fatalf("concurrent write allowed for %+v", tc)
			default:
			}
			cancel()
			if err := <-done; err != context.Canceled {
				t.Fatal(err)
			}
		}
		leave, err := m.enterLifecycle(t.Context(), "b", "")
		if err != nil {
			t.Fatal(err)
		}
		leave()
		closed := make(chan struct{})
		go func() { m.close(); close(closed) }()
		synctest.Wait()
		select {
		case <-closed:
			t.Fatal("closed while an operation was active")
		default:
		}
		held()
		<-closed
		if leave, err := m.enterLifecycle(t.Context(), "a", "cluster"); err == nil {
			leave()
			t.Fatal("accepted work after close")
		}
	})
}

// Функция: измерение ожидания ключа жизненного цикла.
// Требование: различать очередь пула и очередь VMID, включая отмену.
// Реализация: замеряем каждый ключ отдельно, не записывая его значение.
// Результат: готово, ожидание одного пула не задерживает другой.
func TestLifecycleWaitLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		ctx := auth.WithLogger(t.Context(), slog.New(slog.NewTextHandler(&buf, nil)))
		m := &provider{}
		held, err := m.enterLifecycle(ctx, "first", "secret-cluster")
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			leave, err := m.enterLifecycle(ctx, "first", "")
			if err == nil {
				leave()
			}
			done <- err
		}()
		synctest.Wait()
		other, err := m.enterLifecycle(ctx, "other", "")
		if err != nil {
			t.Fatal(err)
		}
		other()
		if buf.Len() != 0 {
			t.Fatal(buf.String())
		}
		timeout, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if _, err = m.enterLifecycle(timeout, "other", "secret-cluster"); err != context.DeadlineExceeded {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		held()
		if err = <-done; err != nil {
			t.Fatal(err)
		}
		got := buf.String()
		if !strings.Contains(got, "scope=pool wait=2s canceled=false") || !strings.Contains(got, "scope=vmid wait=1s canceled=true") || strings.Contains(got, "secret-cluster") {
			t.Fatal(got)
		}
	})
}
