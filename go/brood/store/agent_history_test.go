package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

// FEATURE: история операций контейнера с версии 118.
// SPEC: миграция сохраняет текущий этап, откат и повторное чтение не добавляют событий.
// IMPLEMENTATION: триггеры в транзакции агента; чтение не зависит от памяти процесса.
// RESULT: IMPLEMENTED — обновление и повторное открытие проверены на базе версии 118.
// STATUS: DONE
func TestOperationHistory118(t *testing.T) {
	ctx := t.Context()
	path := release117DB(t)
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(memorySchema + `; ALTER TABLE agents ADD COLUMN no_secrets INTEGER NOT NULL DEFAULT 0 CHECK (no_secrets IN (0,1)); PRAGMA user_version=118`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(t.TempDir(), "snapshot")
	meta, err := SnapshotDatabase(ctx, path, snap)
	if err != nil {
		t.Fatal(err)
	}
	v, err := VerifyDatabaseSchema(ctx, snap, meta.SHA256)
	if err != nil || v.SchemaVersion != 118 || v.TargetVersion != schemaVersion {
		t.Fatal(v, err)
	}
	st, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	events, err := st.AgentOperations(ctx, "swarm", "worker")
	if err != nil || len(events) != 1 || events[0].Stage != "stop" || events[0].Operation != "delete" || !events[0].Unsent {
		t.Fatal(events, err)
	}
	rollback := errors.New("rollback")
	if err = st.WithTx(ctx, func(tx context.Context) error {
		if _, e := st.ConfirmAgentStage(tx, "uid", 7, "op", "stop", "stopped"); e != nil {
			return e
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	a, err := st.ConfirmAgentStage(ctx, "uid", 7, "op", "stop", "stopped")
	if err != nil {
		t.Fatal(err)
	}
	if a, err = st.UpdateAgent(ctx, a, a.Revision); err != nil {
		t.Fatal(err)
	}
	st.Close()
	again, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	events, err = again.AgentOperations(ctx, "swarm", "worker")
	if err != nil || len(events) != 2 || events[0].Stage != "delete" || events[0].At == "" || events[1].Stage != "stop" {
		t.Fatal(events, err)
	}
	if _, err = again.ConfirmAgentDeleted(ctx, "uid", a.Revision, "op"); err != nil {
		t.Fatal(err)
	}
	events, err = again.AgentOperations(ctx, "swarm", "worker")
	if err != nil || len(events) != 3 || events[0].Phase != "deleted" {
		t.Fatal(events, err)
	}
	if _, err = again.AgentOperations(ctx, "other", "worker"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
