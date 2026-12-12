package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestUpgrade115Diagnostics(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct{ name, message, code string }{
		{"known failure", "Proxmox started the operation and reported that it failed. Open the task log of the container in Proxmox for the reason, then retry or delete the agent.", "task_failed"},
		{"pending task", "Proxmox is still working on the operation. brood keeps waiting; no action is needed.", "task_pending"},
		{"refused clone", "No clone was submitted. Proxmox denied access to the API token. Check the image and pool, then delete the agent and create it again.", "clone_refused"},
		{"unrecognized", "Proxmox started the operation and reported that it failed.", "other"},
		{"empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
			if err = migrateSubmission114(ctx, tx); err != nil {
				t.Fatal(err)
			}
			if _, err = tx.Exec(`UPDATE agents SET stage='done',phase='error',unsent=0,error=? WHERE uid='uid'`, tc.message); err != nil {
				t.Fatal(err)
			}
			if err = tx.Commit(); err != nil {
				t.Fatal(err)
			}
			snap := filepath.Join(t.TempDir(), "snapshot.db")
			meta, err := SnapshotDatabase(ctx, path, snap)
			if err != nil {
				t.Fatal(err)
			}
			v, err := VerifyDatabaseSchema(ctx, snap, meta.SHA256)
			if err != nil || v.SchemaVersion != 115 || v.TargetVersion != schemaVersion {
				t.Fatal(v, err)
			}
			for range 2 {
				s, err := Open(ctx, path)
				if err != nil {
					t.Fatal(err)
				}
				a, err := s.GetAgent(ctx, "uid")
				s.Close()
				if err != nil || a.ErrorCode != tc.code || a.Error != tc.message || a.Revision != 7 || a.Unsent {
					t.Fatal(a, err)
				}
			}
		})
	}
}
