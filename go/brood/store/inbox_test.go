package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// FEATURE: входящие в существующей базе 118.
// SPEC: проверка снимка и обновление сохраняют агента и историю роя.
// IMPLEMENTATION: Миграция 119, запись и повторное открытие базы.
// RESULT: IMPLEMENTED — данные прежнего релиза и новое сообщение сохранены.
// STATUS: DONE
func TestInboxUpgrade118(t *testing.T) {
	ctx := t.Context()
	path := release114DB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", dsn(path))
	must(err)
	tx, err := db.Begin()
	must(err)
	defer tx.Rollback()
	must(migrateSubmission114(ctx, tx))
	must(migrateDiagnostics115(ctx, tx))
	must(migrateRollout116(ctx, tx))
	_, err = tx.Exec(memorySchema + `; ALTER TABLE agents ADD COLUMN no_secrets INTEGER NOT NULL DEFAULT 0 CHECK (no_secrets IN (0,1)); PRAGMA user_version=118;
 INSERT INTO users VALUES('u','user',NULL,'',0,0,'','');INSERT INTO projects(id,name,created_at) VALUES('p','project','');INSERT INTO swarms VALUES('swarm','p','u','one','active','','');
 INSERT INTO swarm_memory VALUES('swarm','goal',1,'user','',0,'baseline'); UPDATE agents SET phase='running',no_secrets=1 WHERE uid='uid'`)
	must(err)
	must(tx.Commit())
	must(db.Close())
	snap := filepath.Join(t.TempDir(), "snapshot")
	meta, err := SnapshotDatabase(ctx, path, snap)
	must(err)
	v, err := VerifyDatabaseSchema(ctx, snap, meta.SHA256)
	must(err)
	if v.SchemaVersion != 118 || v.TargetVersion != schemaVersion {
		t.Fatal(v)
	}
	st, err := Open(ctx, path)
	must(err)
	a, err := st.GetAgent(ctx, "uid")
	must(err)
	if !a.NoSecrets || a.Incarnation != 3 {
		t.Fatal(a)
	}
	notes, err := st.ListMemory(ctx, "swarm")
	must(err)
	if len(notes) != 1 || notes[0].Name != "goal" {
		t.Fatal(notes)
	}
	_, err = st.SaveInbox(ctx, a, "hello", "")
	must(err)
	must(st.Close())
	st, err = Open(ctx, path)
	must(err)
	defer st.Close()
	items, err := st.ListInbox(ctx, "u", 0)
	must(err)
	if len(items) != 1 || items[0].Message != "hello" || items[0].Generation != 3 {
		t.Fatal(items)
	}
}
