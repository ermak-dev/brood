package main

import (
	"encoding/json"
	"strings"
	"testing"

	"brood.dev/go/brood/clientapi"
)

// FEATURE: отчёт по расходу проекта для администратора.
// SPEC: запросы без данных не показываются как нулевой расход токенов.
// IMPLEMENTATION: отчёт различает запросы и токены.
// RESULT: IMPLEMENTED
// STATUS: DONE
func TestBudgetReport(t *testing.T) {
	var r clientapi.BudgetReport
	if err := json.Unmarshal([]byte(`{"project":"sample","status":"warning","limit":"10","tokens":8,"requests":2,"unavailable":1,"agents":[{"swarm":"sample/team","agent":"test-agent","requests":1,"unavailable":1}]}`), &r); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := writeBudget(&out, r); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sample/team", "test-agent", "warning", "10", "unavailable"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(out.String())
		}
	}
}
