package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

// runningSessionAgent заводит агента в состоянии, в котором на нём берётся
// броня сессии: running, операция start завершена.
func runningSessionAgent(t *testing.T, st *Store, uid string) Agent {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	seedSwarm(t, st, "project")
	a, err := st.ReserveAgent(ctx, Agent{UID: uid, Name: uid, SwarmID: "project", PoolUID: "pool", CTID: 400, OwnerNonce: uid, OperationID: uid, Resources: Resources{1, 1, 1}})
	must(err)
	_, err = st.conn(ctx).ExecContext(ctx, `UPDATE agents SET phase='running',stage='done',operation='start' WHERE uid=?`, uid)
	must(err)
	a, err = st.GetAgent(ctx, uid)
	must(err)
	return a
}

// Броня сессии (#345): и slash, и restart занимают агента. До исправления
// restart отказывал «only a slash command takes a session reservation», и
// мастер не мог перезапустить ни соседа, ни себя.
func TestSessionOperationReservesRestartAndSlash(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := runningSessionAgent(t, st, "master")
	allow := func(context.Context) error { return nil }
	for _, op := range []string{"restart", "slash"} {
		held, err := st.AcquireActorSessionOperation(ctx, a, "op-"+op, "caller", op, allow)
		if err != nil || held.Operation != op || held.UID != a.UID {
			t.Fatalf("%s reservation: %+v %v", op, held, err)
		}
		var held2 *OperationConflictError
		if _, err := st.AcquireActorSessionOperation(ctx, a, "op-second", "caller", "slash", allow); !errors.As(err, &held2) {
			t.Fatalf("a second reservation on a held agent must conflict, got %v", err)
		}
		if err := st.FinishActorOperation(ctx, held, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.AcquireActorSessionOperation(ctx, a, "op-stop", "caller", "stop", allow); err == nil {
		t.Fatal("only session operations take a session reservation")
	}
	if _, err := st.CurrentActorOperation(ctx, a.UID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the reservation must be released after each operation, got %v", err)
	}
}
