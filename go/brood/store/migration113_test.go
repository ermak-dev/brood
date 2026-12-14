package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func roleFile(t *testing.T, path string) starterRole {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseStarterRole(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestUpgrade113RoleFixtures(t *testing.T) {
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
	for _, key := range []string{"agent", "master"} {
		r := roleFile(t, "migration113/"+key+".md")
		if _, err = tx.Exec(`INSERT INTO agent_roles VALUES (?,?,?,?,?,0,?)`, key, r.Name, r.Prompt, "operator-model", encodeJSON(r.Permissions), r.BuiltinMaster); err != nil {
			t.Fatal(err)
		}
	}
	// При обновлении нельзя ни присваивать роли администратора, ни создавать
	// тёзок, неразличимых при выборе по имени без учёта регистра.
	if _, err = tx.Exec(`INSERT INTO agent_roles VALUES
		('local','Критик','local critique','','[]',0,0),
		('other','проверяющий','local checks','','[]',0,0)`); err != nil {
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
	if err != nil || v.SchemaVersion != 113 || v.TargetVersion != schemaVersion {
		t.Fatalf("preflight: %+v, %v", v, err)
	}
	for pass := 0; pass < 2; pass++ {
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer s.Close()
			for _, key := range []string{"agent", "master"} {
				r, err := s.GetAgentRole(ctx, key)
				want := roleFile(t, "roles/"+key+".md").Prompt
				if pass == 1 && key == "agent" {
					want = "operator prompt"
				}
				if err != nil || r.Prompt != want || r.Model != "operator-model" || r.Default {
					t.Fatalf("%s was not merged field by field: %v", key, err)
				}
			}
			for name, prompt := range map[string]string{
				"Критик": "local critique", "Проверяющий": "local checks",
			} {
				r, err := s.ResolveAgentRole(ctx, name)
				if err != nil || r.Prompt != prompt {
					t.Errorf("unexpected role after upgrade: %s: %v", name, err)
				}
			}
			if _, err := s.ResolveAgentRole(ctx, "Исследователь"); err != nil {
				t.Error(err)
			}
			if pass == 0 {
				if _, err = s.db.Exec(`UPDATE agent_roles SET prompt='operator prompt' WHERE id='agent'`); err != nil {
					t.Fatal(err)
				}
			}
			r, err := s.GetAgentRole(ctx, "")
			if err != nil || r.ID != "role" || r.Prompt != "instructions" {
				t.Fatal("custom default changed", err)
			}
		}()
	}
}
