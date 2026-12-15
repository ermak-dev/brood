package server

import (
	"testing"

	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxmox/relay"
	"brood.dev/go/brood/store"
)

func TestWorkspaceDestructionRequiresOperator(t *testing.T) {
	s, _, _, _, _, _ := cloneSetup(t)
	for _, tool := range []string{"reset", "rm"} {
		args := `{"name":"peer","confirm":true}`
		if _, ok := relay.DecodeSwarmRequest([]byte(`{"tool":"` + tool + `","arguments":` + args + `}`)); ok {
			t.Fatalf("guest confirmation accepted for %s", tool)
		}
		inv, err := command.ParseTool(tool, []byte(args))
		if err != nil {
			t.Fatal(err)
		}
		if refusal, err := s.commandPreflight(t.Context(), store.User{ID: "owner"}, "swarm", inv); refusal != nil || err != nil {
			t.Fatalf("owner denied %s: %v %v", tool, refusal, err)
		}
	}
}
