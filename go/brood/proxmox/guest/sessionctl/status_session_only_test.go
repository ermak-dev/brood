//go:build linux

package sessionctl

import (
	"context"
	"encoding/json"
	"testing"

	"brood.dev/go/brood/proxmox/guest/ptysession"
	"brood.dev/go/brood/proxmox/relay"
)

func TestSessionOnlyStatus(t *testing.T) {
	e, _ := fixture(t)
	e.call = func(context.Context, ptysession.Request) (ptysession.Reply, error) {
		return ptysession.Reply{OK: true, Turn: "working"}, nil
	}
	resp := call(e, "status", `{"session_only":true}`)
	var status relay.AgentStatus
	if !resp.OK || json.Unmarshal([]byte(resp.Text), &status) != nil || status.Session != relay.SessionBusy || status.Clone != relay.CloneUnknown || status.RolloutWorkspace != "" {
		t.Fatalf("session-only status: %+v, %+v", resp, status)
	}
	if resp := call(e, "status", `{"session_only":true,"rollout":true}`); resp.OK {
		t.Fatal("conflicting status modes accepted")
	}
}
