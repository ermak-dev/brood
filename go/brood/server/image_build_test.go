package server

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"brood.dev/go/brood/proxmox"
	"brood.dev/go/brood/store"
)

type cleanupTimeoutPVE struct{ rolloutTestPVE }

func (*cleanupTimeoutPVE) WaitTask(ctx context.Context, task string) error {
	if task == "create" {
		return proxmox.ErrTaskFailed
	}
	<-ctx.Done()
	return ctx.Err()
}

func newFinalizationBuild(t *testing.T) *imageBuild {
	t.Helper()
	return finalizationBuildAt(t, filepath.Join(t.TempDir(), "db"))
}

func finalizationBuildAt(t *testing.T, path string) *imageBuild {
	t.Helper()
	ctx := t.Context()
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.CreateProject(ctx, store.Project{ID: "project", Name: "project"}); err != nil {
		t.Fatal(err)
	}
	im, err := st.CreateProjectImage(ctx, store.ProjectImage{ID: "image", ProjectID: "project", PoolUID: "pool", CTID: 100, OwnerNonce: "nonce", Snapshot: "snapshot", Playbook: "brood.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	return &imageBuild{store: st, image: im, client: &cleanupTimeoutPVE{}}
}

// Ошибка: истечение срока очистки навсегда блокирует следующую сборку.
// Гипотеза: итог пишется с уже истёкшим контекстом очистки.
// Решение: выделить отдельный срок для записи итогового состояния.
// Результат: исправлено, после таймаута сборка переходит в failed и освобождает пул.
func TestImageCleanupTimeoutReleasesBuild(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newFinalizationBuild(t)
		ctx := t.Context()
		b.run(ctx, "create")
		st := b.store
		im, err := st.ProjectImageByID(ctx, b.image.ID)
		if err != nil {
			t.Fatal(err)
		}
		if im.State != "failed" || !strings.Contains(im.Error, "container creation failed") || !strings.Contains(im.Log, "cleanup timed out") {
			t.Errorf("state=%s error=%q log=%q", im.State, im.Error, im.Log)
		}
		im.ID, im.CTID, im.OwnerNonce = "next", 101, "next"
		if _, err := st.CreateProjectImage(ctx, im); err != nil {
			t.Fatal(err)
		}
	})
}

type cleanupOwnershipPVE struct{ cleanupTimeoutPVE }

func (*cleanupOwnershipPVE) InspectOwned(context.Context, proxmox.OwnedCT) (proxmox.CTConfig, error) {
	return proxmox.CTConfig{}, proxmox.ErrOwnership
}

// Ошибка: при отказе очистки предлагается удалить агента, которого у сборки нет.
// Гипотеза: сообщение для агента используется для временного контейнера.
// Решение и результат: отдельная диагностика очистки сообщает об отказе проверки владения.
func TestImageCleanupOwnership(t *testing.T) {
	b := newFinalizationBuild(t)
	b.client = &cleanupOwnershipPVE{}
	b.run(t.Context(), "create")
	im, err := b.store.ProjectImageByID(t.Context(), b.image.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, detail, ok := strings.Cut(im.Log, "== build container cleanup failed")
	if im.State != "failed" || !strings.Contains(im.Error, "container creation failed") || !ok || !strings.Contains(detail, "ownership") || strings.Contains(detail, "agent") || strings.Contains(detail, "retry") {
		t.Fatalf("state=%s error=%q log=%q", im.State, im.Error, im.Log)
	}
}

func buildWithTrigger(t *testing.T, trigger string) *imageBuild {
	t.Helper()
	path := filepath.Join(t.TempDir(), "db")
	b := finalizationBuildAt(t, path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	return b
}

// Ошибка: bro build завершает опрос до получения последней строки.
// Гипотеза: состояние становится видимым раньше журнала.
// Решение и результат: в общей транзакции триггер смены состояния уже видит журнал.
func TestImageFirstTerminalLog(t *testing.T) {
	for _, state := range []string{"failed", "ready"} {
		t.Run(state, func(t *testing.T) {
			b := buildWithTrigger(t, `CREATE TRIGGER check_log BEFORE UPDATE OF state ON project_images
				WHEN (NEW.state='failed' AND instr(NEW.log,'cleanup failed')=0)
				OR (NEW.state='ready' AND instr(NEW.log,'== image ready')=0)
				BEGIN SELECT raise(ABORT,'missing final log'); END`)
			if state == "failed" {
				b.client = &cleanupOwnershipPVE{}
				b.run(t.Context(), "create")
			} else {
				b.publishReady(t.Context())
			}
			im, err := b.store.ProjectImageByID(t.Context(), b.image.ID)
			if err != nil || im.State != state {
				t.Fatalf("state=%s log=%q err=%v", im.State, im.Log, err)
			}
		})
	}
}

// Ошибка: при отказе записи журнала начинается обновление агентов.
// Гипотеза: решение об обновлении учитывает только сохранение состояния.
// Решение и результат: отказ транзакции блокирует публикацию и обновление агентов.
func TestImageFinalLogRejected(t *testing.T) {
	b := buildWithTrigger(t, `CREATE TRIGGER reject_log BEFORE UPDATE OF log ON project_images
		WHEN instr(NEW.log,'== image ready')>0 BEGIN SELECT raise(ABORT,'log rejected'); END`)
	b.onReady = func(context.Context, *imageLog) { t.Fatal("rollout after failed log transaction") }
	b.publishReady(t.Context())
	im, err := b.store.ProjectImageByID(t.Context(), b.image.ID)
	if err != nil {
		t.Fatal(err)
	}
	if im.State != "building" || !strings.Contains(im.Log, "could not save") || strings.Contains(b.log.text(), "image ready") || strings.Contains(b.log.text(), "rollout") {
		t.Fatalf("state=%s log=%q output=%q", im.State, im.Log, b.log.text())
	}
}

func TestImageReadyRejected(t *testing.T) {
	b := newFinalizationBuild(t)
	ctx := t.Context()
	st := b.store
	if err := st.FinishProjectImage(ctx, b.image.ID, "failed", "interrupted"); err != nil {
		t.Fatal(err)
	}
	b.onReady = func(context.Context, *imageLog) { t.Fatal("rollout after rejected state transition") }
	b.publishReady(ctx)
	im, err := st.ProjectImageByID(ctx, b.image.ID)
	if err != nil {
		t.Fatal(err)
	}
	if im.State != "failed" || strings.Contains(im.Log, "image ready") || !strings.Contains(im.Log, "could not save") || strings.Contains(im.Log, "rollout") {
		t.Fatalf("state=%s log=%q", im.State, im.Log)
	}
}

func TestImageReadyAfterCommit(t *testing.T) {
	b := newFinalizationBuild(t)
	calls := 0
	b.onReady = func(ctx context.Context, log *imageLog) {
		calls++
		got, err := b.store.ProjectImageByID(ctx, b.image.ID)
		if err != nil || got.State != "ready" || got.Rollout.State != "running" || got.Log != log.text() || !strings.Contains(got.Log, "image ready") {
			t.Fatalf("publication before commit: %+v %v", got, err)
		}
	}
	b.publishReady(t.Context())
	if calls != 1 {
		t.Fatalf("ready callback count: %d", calls)
	}
}

func TestRolloutPublicationFailure(t *testing.T) {
	b := buildWithTrigger(t, `CREATE TRIGGER reject_rollout BEFORE UPDATE OF rollout_state ON project_images WHEN NEW.rollout_state='running' BEGIN SELECT raise(ABORT,'rollout unavailable'); END`)
	b.onReady = func(context.Context, *imageLog) { t.Fatal("reset attempted before commit") }
	b.publishReady(t.Context())
	im, err := b.store.ProjectImageByID(t.Context(), b.image.ID)
	if err != nil || im.State != "building" || im.Rollout.State != "" || !strings.Contains(im.Log, "could not save") {
		t.Fatal(im, err)
	}
}
