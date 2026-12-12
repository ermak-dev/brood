package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func release114DB(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	path := release112DB(t)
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
	if err = migrateAgents112(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err = migrateRoleFixtures113(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`PRAGMA user_version=114; UPDATE agents SET template='{}',stage='stop',phase='deleting',operation='delete',desired='deleted',upid='',error='stop not requested: временный отказ' WHERE uid='uid'`); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUpgrade114Submission(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, stage, phase, upid, text, diagnostic string
		unsent                                     bool
	}{
		{"stop", "stop", "deleting", "", "stop not requested: временный отказ", "временный отказ", true},
		{"delete", "delete", "stopped", "", "delete not requested", "", true},
		{"exact delimiter", "delete", "stopped", "", "delete not requested: a: b", "a: b", true},
		{"unknown", "delete", "stopped", "", "", "", false},
		{"lookalike", "stop", "stopping", "", "stop not requested!", "stop not requested!", false},
		{"different stage", "stop", "stopping", "", "delete not requested", "delete not requested", false},
		{"bound", "stop", "stopping", "task", "stop not requested", "stop not requested", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := release114DB(t)
			db, err := sql.Open("sqlite", dsn(path))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err = db.Exec(`UPDATE agents SET stage=?,phase=?,upid=?,error=? WHERE uid='uid'`, tc.stage, tc.phase, tc.upid, tc.text); err != nil {
				t.Fatal(err)
			}
			snapshot := filepath.Join(t.TempDir(), "snapshot.db")
			meta, err := SnapshotDatabase(ctx, path, snapshot)
			if err != nil {
				t.Fatal(err)
			}
			v, err := VerifyDatabaseSchema(ctx, snapshot, meta.SHA256)
			if err != nil || v.SchemaVersion != 114 || v.TargetVersion != schemaVersion {
				t.Fatalf("preflight: %+v %v", v, err)
			}
			for range 2 {
				s, err := Open(ctx, path)
				if err != nil {
					t.Fatal(err)
				}
				a, err := s.GetAgent(ctx, "uid")
				s.Close()
				if err != nil || a.Error != tc.diagnostic || a.Unsent != tc.unsent || a.Revision != 7 || a.UPID != tc.upid || a.OwnerNonce != "nonce" || a.Stage != tc.stage || a.OperationID != "op" {
					t.Fatalf("agent after migration: %+v %v", a, err)
				}
				var pending bool
				if err = db.QueryRow(`SELECT unsent FROM agents WHERE uid='uid'`).Scan(&pending); err != nil || pending != tc.unsent {
					t.Fatalf("unsent=%v: %v", pending, err)
				}
			}
		})
	}
}

func TestUpgrade114Rollback(t *testing.T) {
	path := release114DB(t)
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`DROP INDEX agents_live_name`); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(context.Background(), path); err == nil {
		s.Close()
		t.Fatal("accepted missing index")
	}
	var version, columns int
	var text string
	if err = db.QueryRow(`SELECT (SELECT user_version FROM pragma_user_version),(SELECT count(*) FROM pragma_table_info('agents') WHERE name='unsent'),error FROM agents WHERE uid='uid'`).Scan(&version, &columns, &text); err != nil || version != 114 || columns != 0 || text != "stop not requested: временный отказ" {
		t.Fatal(version, columns, text, err)
	}
}
