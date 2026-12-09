package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// Схема релиза 112 не должна строиться из текущего реестра: изменение
// последнего иначе изменит и исходные условия проверки обновления.
func release112DB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "brood.db")
	ddl, err := os.ReadFile("testdata/release112.sql")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(string(ddl)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO agent_roles VALUES ('role','Custom','instructions','model','[]',1,0);
 INSERT INTO managed_pools VALUES ('pool','pool','conn','source','fingerprint','[]',1,1,1,1,'template','enabled',1,'created','updated');
 INSERT INTO agents VALUES ('uid','worker','swarm','pool','cluster','template',3,'running','running',10,20,30,123,'nonce','op','start','upid','',7,'created','updated','done','role','operator','','origin');
 INSERT INTO actor_operations VALUES ('uid','restart-token',3,'caller','restart',1,'unconfirmed');
 INSERT INTO telegram_session_errors VALUES ('uid',3,'session','turn');`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE agents SET parent_uid='master' WHERE uid='uid'`); err == nil {
		t.Fatal("release fixture lacks the old constraint")
	}
	return path
}

func TestUpgrade112Rollback(t *testing.T) {
	ctx := context.Background()
	path := release112DB(t)
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP INDEX agents_live_name`); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(ctx, path); err == nil {
		s.Close()
		t.Fatal("accepted an incomplete release 112 schema")
	}
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != 112 {
		t.Fatalf("version after refusal: %d, %v", version, err)
	}
	if _, err := db.Exec(`UPDATE agents SET parent_uid='master' WHERE uid='uid'`); err == nil {
		t.Fatal("old constraint lost after refusal")
	}
}

func TestUpgradeFromRelease112(t *testing.T) {
	ctx := context.Background()
	path := release112DB(t)
	snapshot := filepath.Join(t.TempDir(), "snapshot.db")
	meta, err := SnapshotDatabase(ctx, path, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("deploy preflight", func(t *testing.T) {
		v, err := VerifyDatabaseSchema(ctx, snapshot, meta.SHA256)
		if err != nil {
			t.Fatal(err)
		}
		if !v.Verified || v.SchemaVersion != 112 || v.TargetVersion != schemaVersion {
			t.Fatal(v)
		}
		v2, err := VerifyDatabaseSchema(ctx, snapshot, meta.SHA256)
		if err != nil || v2 != v {
			t.Fatalf("snapshot changed: %v %v", v2, err)
		}
	})
	t.Run("server start", func(t *testing.T) {
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		var v int
		if err = s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != schemaVersion {
			t.Fatalf("version %d: %v", v, err)
		}
		var n int
		if err = s.db.QueryRow(`SELECT count(*) FROM agents a JOIN actor_operations o ON o.actor_uid=a.uid JOIN telegram_session_errors e ON e.actor_uid=a.uid JOIN agent_roles r ON r.id=a.live_role_id WHERE a.owner_nonce='nonce' AND a.ctid=123 AND a.revision=7 AND a.delegator_id='operator' AND o.operation_id='restart-token' AND e.turn_id='turn' AND r.prompt='instructions'`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("lost agent or dependent data: count %d, %v", n, err)
		}
		if _, err = s.db.Exec(`UPDATE agents SET parent_uid='master' WHERE uid='uid'`); err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec(`UPDATE agents SET ctid=-1 WHERE uid='uid'`); err == nil {
			t.Fatal("unrelated constraint lost")
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
		reopened, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		reopened.Close()
	})
}
