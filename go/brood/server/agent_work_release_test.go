package server

import (
	"encoding/json"
	"strings"
	"testing"

	"brood.dev/go/brood/proxmox/relay"
)

func TestGuestReleaseInAgentWork(t *testing.T) {
	id := strings.Repeat("ba", 32)
	for _, value := range []string{id, ""} {
		var status relay.AgentStatus
		if err := json.Unmarshal([]byte(`{"session":"busy","release_id":"`+value+`"}`), &status); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(workVerdict(status, false))
		if err != nil {
			t.Fatal(err)
		}
		var work map[string]any
		if err := json.Unmarshal(raw, &work); err != nil {
			t.Fatal(err)
		}
		release, present := work["release_id"]
		if value != "" && release != value || value == "" && present {
			t.Fatalf("reported %q, API work %s", value, raw)
		}
	}
}
