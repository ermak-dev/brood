package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"brood.dev/go/brood/clientapi"
)

func TestAgentsActionReport(t *testing.T) {
	var agents []clientapi.Agent
	if err := json.Unmarshal([]byte(`[{"name":"slow","phase":"error","blockedActions":{"terminal":"terminal_not_running","start":"clone_unconfirmed","stop":"clone_unconfirmed","reset":"clone_unconfirmed","delete":"clone_unconfirmed"}},{"name":"waiting","phase":"stopped","blockedActions":{"start":"in_progress","terminal":"terminal_not_running"}}]`), &agents); err != nil {
		t.Fatal(err)
	}
	rows := allRows(agents)
	b, err := json.Marshal(rows)
	if err != nil || !strings.Contains(string(b), `"delete":"clone_unconfirmed"`) {
		t.Fatal(string(b), err)
	}
	var out strings.Builder
	table := agentsTable(rows, false, time.Now())
	if err := table.write(&out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "stop,reset,rm") || strings.Contains(out.String(), "start,") {
		t.Fatal(out.String())
	}
}

// FEATURE: bro operations показывает этапы и диагностику.
// SPEC: этап остановки при удалении отличается от самого удаления.
func TestOperationsTable(t *testing.T) {
	var out strings.Builder
	rows := operationsTable([]clientapi.AgentOperation{{At: "2026-01-01", Operation: "delete", Stage: "stop", Phase: "error", Error: "check pool"}})
	if err := rows.write(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2026-01-01", "delete", "stop", "error", "check pool"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal(out.String())
		}
	}
}
