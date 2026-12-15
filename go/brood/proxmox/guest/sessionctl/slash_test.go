//go:build linux

package sessionctl

import (
	"context"
	"encoding/json"
	"testing"

	"brood.dev/go/brood/proxmox/guest/ptysession"
	"brood.dev/go/brood/proxmox/relay"
)

func TestSlashUsesSessionEvidence(t *testing.T) {
	for _, tc := range []struct{ cmd, source, receipt, id, epoch, outcome string }{
		{"/clear", "clear", "def", "def", "epoch", "completed"},
		{"/reset", "clear", "def", "def", "epoch", "completed"},
		{"/new topic", "clear", "def", "def", "epoch", "completed"},
		{"/clear", "clear", "", "abc", "epoch", "unconfirmed"},
		{"/clear", "clear", "abc", "abc", "epoch", "unconfirmed"},
		{"/clear", "clear", "def", "def", "other", "unknown"},
		{"/clear", "clear", "def", "ghi", "epoch", "unknown"},
		{"/resume def", "resume", "def", "def", "epoch", "completed"},
		{"/compact", "compact", "abc", "abc", "epoch", "completed"},
		{"/clearer", "", "", "abc", "epoch", "submitted"},
		{"/status", "", "", "abc", "epoch", "submitted"},
	} {
		t.Run(tc.cmd+tc.outcome, func(t *testing.T) {
			e, _ := fixture(t)
			writes := 0
			e.prove = func(context.Context) (identity, error) {
				id := fixtureIdentity()
				if writes != 0 {
					id.SessionID = tc.id
					id.Epoch = tc.epoch
				}
				return id, nil
			}
			e.call = func(_ context.Context, r ptysession.Request) (ptysession.Reply, error) {
				if r.Action != "input" || string(r.Data) != tc.cmd+"\r" || r.Watch != tc.source || r.Proof != "holder" {
					t.Fatalf("unexpected PTY action: %+v", r)
				}
				writes++
				reply := liveReply()
				reply.Receipt = tc.receipt
				return reply, nil
			}
			raw, _ := json.Marshal(map[string]string{"command": tc.cmd})
			got := e.handle(t.Context(), relay.SessionRequest{Caller: "telegram:1", Operation: "slash", Arguments: raw})
			if writes != 1 || got.Outcome != tc.outcome || got.OK != (tc.outcome == "completed" || tc.outcome == "submitted") {
				t.Fatal(writes, got)
			}
		})
	}
}
