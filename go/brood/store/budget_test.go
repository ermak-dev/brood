package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

// FEATURE: учёт расхода шлюза и бюджет проекта после перехода с версии 122.
// SPEC: отказ только новой работе, расход удалённых агентов сохраняется.
// IMPLEMENTATION: миграция сохраняет проект, лимит действует в транзакции.
// RESULT: IMPLEMENTED
// STATUS: DONE
func TestGatewayBudget(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "db")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	st, err := Open(ctx, path)
	must(err)
	seedSwarm(t, st, "a", "b")
	_, err = st.db.Exec(`DROP TABLE gateway_usage; DROP TABLE project_budgets; PRAGMA user_version=122`)
	must(err)
	st.Close()
	st, err = Open(ctx, path)
	must(err)
	defer st.Close()
	must(st.CreateSwarm(ctx, Swarm{ID: "a2", Name: "second", ProjectID: "a", OwnerID: "owner"}))
	reserve := func(uid, sw string, id int) error {
		_, err := st.ReserveAgent(ctx, Agent{UID: uid, Name: "same", SwarmID: sw, PoolUID: "pool", CTID: id, OwnerNonce: uid, OperationID: uid, Resources: Resources{1, 1, 1}})
		return err
	}
	must(reserve("one", "a", 301))
	must(reserve("two", "a2", 302))
	if err = st.BeginGatewayRequest(ctx, "one", 2); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	must(st.BeginGatewayRequest(ctx, "one", 1))
	must(st.RecordGatewayTokens(ctx, "one", GatewayTokens{Input: 2, Output: 3, CacheRead: 1, CacheWrite: 2}))
	must(st.BeginGatewayRequest(ctx, "two", 1))
	report, err := st.ProjectBudget(ctx, "a")
	must(err)
	if report.Limit != nil || report.Tokens != 8 || report.Requests != 2 || report.Unavailable != 1 || len(report.Swarms) != 2 || len(report.Agents) != 2 || report.Agents[0].Tokens+report.Agents[1].Tokens != 8 {
		t.Fatal(report)
	}
	limit := int64(10)
	must(st.SetProjectBudget(ctx, "a", &limit))
	report, err = st.ProjectBudget(ctx, "a")
	must(err)
	if report.Status != "warning" {
		t.Fatal(report)
	}
	must(st.RecordGatewayTokens(ctx, "two", GatewayTokens{Input: 2}))
	must(st.WithTx(ctx, func(ctx context.Context) error {
		if !errors.Is(st.CheckProjectBudget(ctx, "a"), ErrBudgetExceeded) {
			t.Fatal("limit not enforced")
		}
		return nil
	}))
	must(st.BeginGatewayRequest(ctx, "one", 1))
	must(st.RecordGatewayTokens(ctx, "one", GatewayTokens{Output: 1}))
	_, err = st.db.Exec(`UPDATE agents SET phase='deleted' WHERE uid='one'`)
	must(err)
	if err = reserve("new", "a", 303); !errors.Is(err, ErrBudgetExceeded) {
		t.Fatal(err)
	}
	must(reserve("other", "b", 304))
	must(st.SetProjectBudget(ctx, "a", nil))
	must(reserve("new", "a", 303))
	report, err = st.ProjectBudget(ctx, "a")
	must(err)
	if report.Tokens != 11 || report.Unavailable != 0 || report.Status != "unlimited" {
		t.Fatal(report)
	}
}
