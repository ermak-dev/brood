package main

import (
	"encoding/json"
	"strings"
	"testing"

	"brood.dev/go/brood/clientapi"
)

func TestReleaseInAgentsJSON(t *testing.T) {
	id := strings.Repeat("ac", 32)
	var agents []clientapi.Agent
	if err := json.Unmarshal([]byte(`[{"work":{"release_id":"`+id+`"}},{"work":{"activity":"free"}}]`), &agents); err != nil {
		t.Fatal(err)
	}
	rows, err := json.Marshal(allRows(agents))
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(rows, &got); err != nil {
		t.Fatal(err)
	}
	if got[0]["release_id"] != id || got[1]["release_id"] != nil {
		t.Fatal(string(rows))
	}
}
