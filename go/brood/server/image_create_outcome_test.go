package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brood.dev/go/brood/proxmox"
	"brood.dev/go/brood/store"
)

type imageCreatePVE struct {
	proxmoxAPI
	calls    int
	accepted *proxmox.CTSpec
	refuse   bool
	cancel   context.CancelFunc
}

func (*imageCreatePVE) NextID(context.Context) (int, error) { return 123, nil }

func (p *imageCreatePVE) Create(_ context.Context, spec proxmox.CTSpec) (string, error) {
	p.calls++
	p.cancel()
	if p.refuse {
		return "", proxmox.ErrPermission
	}
	p.accepted = &spec
	return "", fmt.Errorf("private response: %w", proxmox.ErrUncertain)
}

// BUG: потеря ответа после принятого Create выдавалась за отказ Proxmox.
// HYPOTHESIS: startImageBuild одинаково обрабатывает все ошибки Create.
// SOLUTION: только unsent позволяет утверждать, что контейнер не создан.
// RESULT: FIXED — отказ и запись образа требуют сверки без повторного Create.
// STATUS: FIXED
func TestImageBuildCreateOutcome(t *testing.T) {
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "db")
	st, err := store.Open(ctx, db)
	must(err)
	defer st.Close()
	identity, err := loadAgentIdentity(db)
	must(err)
	must(os.WriteFile(filepath.Join(dir, "brood-guest"), []byte("guest"), 0600))
	m := &provider{server: &Server{store: st, artifactsDir: dir}, identity: identity, buildContext: ctx,
		registry: &proxmoxRegistry{publicOrigin: "https://test.invalid", relaySecret: strings.Repeat("a", 32), pools: map[string]proxmoxPool{"pool": {
			endpoint: "https://test.invalid", node: "node", resourcePool: "rp", storage: "disk", network: "net",
			runtime: &proxmoxRuntimeConfig{template: "local:base", digest: "sha256:" + strings.Repeat("a", 64), actors: 1, diskGiB: 10, cpuMillicores: 1000, memoryBytes: 1024 * mib},
		}}}}
	pool, err := m.configuredPool("pool")
	must(err)
	pool.UID = "pool"
	_, err = st.CreatePool(ctx, pool)
	must(err)
	// BUG: при отказе записи результата пользователь не узнаёт, что сборка зависла.
	// HYPOTHESIS: startImageBuild игнорирует ошибку FinishProjectImage.
	// SOLUTION: ограничить время записи независимо от отмены запроса и проверить результат.
	// RESULT: FIXED — при отказе SQLite ответ предупреждает о возможном состоянии building.
	// STATUS: FIXED
	raw, err := sql.Open("sqlite", db)
	must(err)
	defer raw.Close()
	_, err = raw.Exec(`CREATE TRIGGER reject_finish BEFORE UPDATE OF state ON project_images
		WHEN NEW.project_id LIKE '%-db' AND NEW.state = 'failed'
		BEGIN SELECT RAISE(ABORT, 'private database error'); END`)
	must(err)
	for _, name := range []string{"refused", "uncertain", "refused-db", "uncertain-db"} {
		t.Run(name, func(t *testing.T) {
			if err := st.CreateProject(ctx, store.Project{ID: name, Name: name}); err != nil {
				t.Fatal(err)
			}
			request, cancel := context.WithCancel(ctx)
			defer cancel()
			pve := &imageCreatePVE{refuse: strings.HasPrefix(name, "refused"), cancel: cancel}
			m.clients = map[string]proxmoxAPI{pool.UID: pve}
			_, err := m.startImageBuild(request, name, pool.Name, "snapshot", nil, "user", false)
			var refusal *imageRefusal
			if !errors.As(err, &refusal) || pve.calls != 1 {
				t.Fatalf("Create calls = %d, error = %v", pve.calls, err)
			}
			images, err := st.ListProjectImages(ctx, name)
			if err != nil || len(images) != 1 {
				t.Fatal(images, err)
			}
			i := images[0]
			if strings.HasSuffix(name, "-db") {
				detail := refusal.detail
				if i.State != "building" || i.Error != "" || !strings.Contains(detail, "building") || !strings.Contains(detail, "administrator") || strings.Contains(detail, "failed image") || strings.Contains(detail, "private") {
					t.Fatalf("state = %s, unrecorded result: %s", i.State, detail)
				}
				if pve.refuse {
					if !strings.Contains(detail, "was not created") || !strings.Contains(detail, "permission") {
						t.Fatal(detail)
					}
				} else if !strings.Contains(detail, "may exist") || !strings.Contains(detail, "Check") || strings.Contains(detail, "was not created") {
					t.Fatal(detail)
				}
				return
			}
			if i.State != "failed" || i.Error != refusal.detail {
				t.Fatal(i, refusal)
			}
			if pve.refuse {
				if !strings.Contains(i.Error, "was not created") || !strings.Contains(i.Error, "permission") {
					t.Fatal(i.Error)
				}
				return
			}
			if i.CTID != pve.accepted.VMID || imageOwned(i).Owner != pve.accepted.Owner {
				t.Fatal("lost build container identity")
			}
			if strings.Contains(i.Error, "was not created") || strings.Contains(i.Error, "agent") || strings.Contains(i.Error, "private response") || !strings.Contains(i.Error, "may exist") || !strings.Contains(i.Error, "Check") || !strings.Contains(i.Error, "Proxmox") {
				t.Fatalf("misleading image diagnostic: %s", i.Error)
			}
		})
	}
}
