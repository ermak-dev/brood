package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// FEATURE: Модель агента при обновлении с версии 118.
// SPEC: У существующего агента нет переопределения, роль и запрет секретов сохраняются.
// IMPLEMENTATION: Проверяем снимок и открываем базу предыдущего релиза.
// RESULT: IMPLEMENTED
// STATUS: DONE
func TestUpgrade118AgentModel(t *testing.T) {
	ctx := t.Context()
	path := release117DB(t)
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(memorySchema + `; ALTER TABLE agents ADD COLUMN no_secrets INTEGER NOT NULL DEFAULT 0 CHECK (no_secrets IN (0,1)); UPDATE agents SET no_secrets=1; PRAGMA user_version=118`)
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
	if err != nil || v.SchemaVersion != 118 || v.TargetVersion <= 118 {
		t.Fatal(v, err)
	}
	st, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, err := st.GetAgent(ctx, "uid")
	if err != nil || a.Role != "role" || !a.NoSecrets || a.Model != "" {
		t.Fatal(a, err)
	}
}
