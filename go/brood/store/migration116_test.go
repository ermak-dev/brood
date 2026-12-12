package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestUpgrade116Rollout(t *testing.T) {
	ctx := context.Background()
	path := release114DB(t)
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, upgrade := range []func(context.Context, *sql.Tx) error{migrateSubmission114, migrateDiagnostics115} {
		if err = upgrade(ctx, tx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = tx.Exec(`INSERT INTO projects(id,name,created_at) VALUES('project','sample','created'); INSERT INTO project_images VALUES('image','project','pool',101,'nonce','ready','snap','brood.yaml','','old log','created','updated')`); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(t.TempDir(), "snapshot.db")
	meta, err := SnapshotDatabase(ctx, path, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	v, err := VerifyDatabaseSchema(ctx, snapshot, meta.SHA256)
	if err != nil || v.SchemaVersion != 116 || v.TargetVersion != schemaVersion {
		t.Fatal(v, err)
	}
	st, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	old, err := st.ProjectImageByID(ctx, "image")
	if err != nil || old.State != "ready" || old.Log != "old log" || old.Rollout != (ImageRollout{}) {
		t.Fatal(old, err)
	}
	if err := st.SaveImageRollout(ctx, old.ID, ImageRollout{State: "running", Requested: 2, Skipped: 3, Unconfirmed: 1}, "progress"); err != nil {
		t.Fatal(err)
	}
	if err := st.FailBuildingProjectImages(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := st.ProjectImageByID(ctx, old.ID)
	if err != nil || got.State != "ready" || got.Log != "progress" || got.Rollout != (ImageRollout{State: "interrupted", Requested: 2, Skipped: 3, Unconfirmed: 1}) {
		t.Fatal(got, err)
	}
	if err := st.SaveImageRollout(ctx, old.ID, ImageRollout{State: "completed"}, "late"); err == nil {
		t.Fatal("overwrote the interrupted report")
	}
}
