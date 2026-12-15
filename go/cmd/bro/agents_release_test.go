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
	if err := json.Unmarshal([]byte(`[{"work":{"session":"idle","workspace":"nonempty","release_id":"`+id+`"}},{"work":{"activity":"free"}}]`), &agents); err != nil {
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
	if got[0]["session"] != "idle" || got[0]["workspace"] != "nonempty" || got[1]["workspace"] != nil || got[0]["release_id"] != id || got[1]["release_id"] != nil {
		t.Fatal(string(rows))
	}
}

// FEATURE: видимость режима доставки в JSON для оператора.
// SPEC: признак сохраняется без работающей сессии, старый ответ не меняется.
func TestNoSecretsInAgentsJSON(t *testing.T) {
	rows, err := json.Marshal(allRows([]clientapi.Agent{{Name: "review", Phase: "stopped", NoSecrets: true}, {Name: "normal"}}))
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err = json.Unmarshal(rows, &got); err != nil || len(got) != 2 || got[0]["no_secrets"] != true || got[1]["no_secrets"] != nil {
		t.Fatal(string(rows), err)
	}
}
