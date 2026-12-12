package server

import (
	"testing"

	"brood.dev/go/brood/store"
)

func TestUnsubmittedStage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		agent store.Agent
		want  submission
	}{
		{"explicit start before dispatch", store.Agent{Operation: "start", Stage: "start", Phase: "stopped", Desired: "running"}, submitStart},
		{"start response lost", store.Agent{Operation: "start", Stage: "start", Phase: "provisioning", Desired: "running"}, noSubmission},
		{"reset start is not explicit", store.Agent{Operation: "reset", Stage: "start", Phase: "stopped", Desired: "running"}, noSubmission},
		{"cancelled start", store.Agent{Operation: "start", Stage: "start", Phase: "stopped", Desired: "stopped"}, noSubmission},
		{"stop refused before dispatch", store.Agent{Stage: "stop", Phase: "running", Error: "cannot inspect"}, submitStop},
		{"stop with diagnostic", store.Agent{Stage: "stop", Phase: "stopping", Error: "stop not requested: cannot inspect"}, submitStop},
		{"reset before stop", store.Agent{Operation: "reset", Stage: "stop", Phase: "deleting", Error: "stop not requested"}, submitStop},
		{"old unmarked stop", store.Agent{Stage: "stop", Phase: "stopping"}, noSubmission},
		{"confirmed stop awaiting delete", store.Agent{Stage: "delete", Phase: "stopped", Error: "delete not requested"}, submitDelete},
		{"old unmarked delete", store.Agent{Stage: "delete", Phase: "stopped"}, noSubmission},
		{"mismatched marker", store.Agent{Stage: "delete", Phase: "stopped", Error: "stop not requested"}, noSubmission},
		{"unknown create", store.Agent{Stage: "create", Phase: "provisioning"}, noSubmission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := unsubmittedStage(tc.agent); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			bound := tc.agent
			bound.UPID = "UPID:existing-task"
			if got := unsubmittedStage(bound); got != noSubmission {
				t.Fatalf("would resubmit %v with a bound task", got)
			}
		})
	}
}
