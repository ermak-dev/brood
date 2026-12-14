package server

import (
	"encoding/json"
	"errors"
	"testing"

	"brood.dev/go/brood/command"
)

// Даже при неопределённом исходе отказ нельзя превращать в успех или отдавать частичные данные.
func TestGuestCommandReplies(t *testing.T) {
	data := json.RawMessage(`{"value":1}`)
	for _, outcome := range []string{"", "unconfirmed"} {
		result := command.Result{Outcome: outcome, Text: "partial", Data: data}
		r := commandSwarmResponse(result, errors.New("offline"))
		if r.OK || r.Text != "offline" || r.Outcome != outcome || len(r.Data) != 0 {
			t.Fatal(r)
		}
	}
	for outcome, ok := range map[string]bool{"completed": true, "accepted": true, "": true, "unconfirmed": false, "unknown": false, "failed": false, "refused": false, "unsupported": false, "queued": false} {
		r := commandSwarmResponse(command.Result{Outcome: outcome, Data: data}, nil)
		if r.OK != ok || r.Text != "(empty)" || r.Outcome != outcome || string(r.Data) != string(data) {
			t.Fatal(r)
		}
	}
}
