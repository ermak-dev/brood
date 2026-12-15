package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func release117DB(t *testing.T) string {
	t.Helper()
	ctx := t.Context()
	path := release114DB(t)
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []func(context.Context, *sql.Tx) error{migrateSubmission114, migrateDiagnostics115, migrateRollout116} {
		if err = step(ctx, tx); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	db.Close()
	return path
}

// FEATURE: история роя переживает переход с релиза 117.
// SPEC: проверка относится только к прочитанной версии, правки не теряются.
func TestMemoryHistory(t *testing.T) {
	ctx := context.Background()
	path := release117DB(t)
	snap := filepath.Join(t.TempDir(), "snapshot")
	meta, err := SnapshotDatabase(ctx, path, snap)
	if err != nil {
		t.Fatal(err)
	}
	v, err := VerifyDatabaseSchema(ctx, snap, meta.SHA256)
	if err != nil || v.SchemaVersion != 117 || v.TargetVersion != schemaVersion {
		t.Fatal(v, err)
	}
	st, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if a, err := st.GetAgent(ctx, "uid"); err != nil || a.NoSecrets || a.Name != "worker" || a.Incarnation != 3 {
		t.Fatal(a, err)
	}
	if _, err = st.db.Exec(`INSERT INTO users VALUES('u','user',NULL,'',0,0,'','');INSERT INTO projects(id,name,created_at) VALUES('p','project','');INSERT INTO swarms VALUES('a','p','u','one','active','',''),('b','p','u','two','active','','')`); err != nil {
		t.Fatal(err)
	}
	entry := MemoryEntry{MemoryHead: MemoryHead{Name: "goal", Author: "operator: user"}, Body: "baseline"}
	first, err := st.PutMemory(ctx, "a", entry)
	if err != nil || first.Version != 1 {
		t.Fatal(first, err)
	}
	if _, err = st.PutMemory(ctx, "a", entry); !errors.Is(err, ErrMemoryConflict) {
		t.Fatal(err)
	}
	check := MemoryCheck{Author: "reviewer", Source: "agent", Method: "read", Outcome: "verified", Evidence: "observed baseline"}
	if _, err = st.CheckMemory(ctx, "b", "goal", 1, check); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = st.CheckMemory(ctx, "a", "goal", 1, check); err != nil {
		t.Fatal(err)
	}
	entry.Version = 1
	entry.Body = "changed"
	entry.Archived = true
	if _, err = st.PutMemory(ctx, "a", entry); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetMemory(ctx, "a", "goal", 0)
	if err != nil || got.Version != 2 || !got.Archived || len(got.Checks) != 0 {
		t.Fatal(got, err)
	}
	old, err := st.GetMemory(ctx, "a", "goal", 1)
	if err != nil || old.Body != "baseline" || len(old.Checks) != 1 || old.Checks[0].Author != "reviewer" {
		t.Fatal(old, err)
	}
	if _, err = st.GetMemory(ctx, "b", "goal", 1); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	heads, err := st.ListMemory(ctx, "a")
	if err != nil || len(heads) != 1 || heads[0] != got.MemoryHead {
		t.Fatal(heads, err)
	}
	for _, body := range []string{" ", strings.Repeat("я", 4097)} {
		entry.Body = body
		entry.Version = 2
		if _, err = st.PutMemory(ctx, "a", entry); !errors.Is(err, ErrMemoryInput) {
			t.Fatal(err)
		}
	}
}
