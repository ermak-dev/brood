package server

import (
	"encoding/json"
	"strings"
	"testing"

	"brood.dev/go/brood/command"
)

func TestAddValidatesAgentNameAtServer(t *testing.T) {
	for _, tc := range []struct {
		name  string
		valid bool
	}{
		{"a", true}, {"peer-1", true}, {strings.Repeat("a", 63), true},
		{"Peer", false}, {"-peer", false}, {"peer-", false}, {"peer_name", false},
		{"../peer", false}, {"two peers", false}, {strings.Repeat("a", 64), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]string{"name": tc.name})
			if err != nil {
				t.Fatal(err)
			}
			args, err := parseActorCommand(command.Invocation{Name: "add", Arguments: raw})
			if tc.valid && (err != nil || args.Name != tc.name) {
				t.Fatalf("add: %+v, %v", args, err)
			}
			if !tc.valid && (err == nil || !strings.Contains(err.Error(), "nothing changed")) {
				t.Fatalf("invalid name: %v", err)
			}
		})
	}
}
