package server

import (
	"errors"
	"strings"
	"testing"

	"brood.dev/go/brood/command"
)

func TestTelegramSlashReceipt(t *testing.T) {
	const path = "project/team/master"
	const result = "Conversation cleared. Ready for a new task."
	for _, cmd := range []string{"/clear", "/reset", "/new"} {
		if got := telegramSlashResult(path, cmd, command.Result{Outcome: "completed", Text: result}, nil); got.text != path+": "+result {
			t.Fatal(got.text)
		}
	}
	for _, outcome := range []string{"observed", "submitted", "unknown", "unconfirmed"} {
		var err error
		if outcome == "unknown" || outcome == "unconfirmed" {
			err = errors.New("no receipt")
		}
		got := telegramSlashResult(path, "/reset", command.Result{Outcome: outcome, Text: "private terminal output"}, err)
		if strings.Contains(got.text, "private") || !strings.Contains(got.text, path) || !strings.Contains(got.text, "Check") {
			t.Fatal(got.text)
		}
	}
}
