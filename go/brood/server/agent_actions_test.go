package server

import (
	"testing"

	"brood.dev/go/brood/store"
)

func TestAgentActionHints(t *testing.T) {
	for _, tc := range []struct {
		name    string
		a       store.Agent
		pool    string
		allowed string
	}{
		{"running", store.Agent{Stage: "done", Phase: "running", Desired: "running"}, "enabled", "terminal stop reset delete"},
		{"stopped", store.Agent{Stage: "done", Phase: "stopped", Desired: "stopped"}, "enabled", "start reset delete"},
		{"waiting start", store.Agent{Operation: "start", Stage: "start", Phase: "stopped", Desired: "running"}, "enabled", "stop reset delete"},
		{"unknown clone", store.Agent{Operation: "create", Stage: "create", Phase: "error", Template: store.TemplateSnapshot{URI: store.ProjectImageURI("img")}}, "enabled", ""},
		{"known create task", store.Agent{Operation: "create", Stage: "create", Phase: "provisioning", UPID: "task"}, "enabled", "delete"},
		{"lost stop", store.Agent{Stage: "stop", Phase: "error"}, "enabled", ""},
		{"pending delete", store.Agent{Stage: "delete", Phase: "stopped", Unsent: true}, "enabled", ""},
		{"delete failed", store.Agent{Stage: "done", Phase: "error", Desired: "deleted"}, "enabled", "delete"},
		{"draining", store.Agent{Stage: "done", Phase: "stopped"}, "draining", "delete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			blocked := blockedActions(tc.a, store.Pool{State: tc.pool})
			got := ""
			for _, name := range []string{"terminal", "start", "stop", "reset", "delete"} {
				if blocked[name] == "" {
					if got != "" {
						got += " "
					}
					got += name
				}
			}
			if got != tc.allowed {
				t.Fatalf("available: %s, want %s; reasons: %v", got, tc.allowed, blocked)
			}
		})
	}
}
