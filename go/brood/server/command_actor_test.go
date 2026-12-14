package server

import (
	"strings"
	"testing"

	"brood.dev/go/brood/store"
)

// ownershipRefusal (#342): роль решает, кто действует, рой — на ком. Агент с
// правом действует на любом агенте своего роя, включая себя для restart:
// новая сессия продолжает диалог. Себя он не останавливает, не сбрасывает и
// не удаляет: потерявший сессию агент не доложит и не вернётся.
func TestOwnershipRefusalKeepsOnlySelfDestruction(t *testing.T) {
	self := store.Agent{UID: "master-uid", Name: "master"}
	peer := store.Agent{UID: "worker-uid", Name: "worker"}
	for _, tc := range []struct {
		name   string
		target store.Agent
		tool   string
		refuse bool
	}{
		{"restart self", self, "restart", false},
		{"fresh self", self, "fresh", true},
		{"fresh peer", peer, "fresh", false},
		{"restart a peer", peer, "restart", false},
		{"start a peer", peer, "start", false},
		{"stop a peer", peer, "stop", false},
		{"reset a peer", peer, "reset", false},
		{"rm a peer", peer, "rm", false},
		{"slash a peer", peer, "slash", false},
		{"tail a peer", peer, "tail", false},
		{"stop self", self, "stop", true},
		{"reset self", self, "reset", true},
		{"rm self", self, "rm", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reason := ownershipRefusal(self, tc.target, tc.tool)
			if (reason != "") != tc.refuse {
				t.Fatalf("reason %q", reason)
			}
			if tc.refuse && (!strings.Contains(reason, "nothing changed") || !strings.Contains(reason, tc.tool+" itself")) {
				t.Fatalf("refusal must name the action and say nothing changed: %q", reason)
			}
		})
	}
}
