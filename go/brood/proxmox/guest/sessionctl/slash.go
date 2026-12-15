//go:build linux

package sessionctl

import (
	"context"
	"strings"
	"time"

	"brood.dev/go/brood/proxmox/guest/ccmsg"
	"brood.dev/go/brood/proxmox/guest/ptysession"
	"brood.dev/go/brood/proxmox/relay"
)

func (e *engine) slash(ctx context.Context, before identity, cmd string) relay.SessionResponse {
	req := ptysession.Request{Action: "input", Proof: before.HolderProof, Data: []byte(cmd + "\r"), Previous: before.SessionID}
	name, arg, _ := strings.Cut(cmd, " ")
	var check func() bool
	var result string
	switch name {
	case "/clear", "/reset", "/new":
		req.Watch = "clear"
		result = "Conversation cleared. Ready for a new task."
	case "/compact":
		req.Watch = "compact"
		result = "Conversation compacted."
	case "/resume":
		req.Watch = "resume"
		result = "Conversation resumed."
	case "/model":
		if arg != "" && savedModel(e.config) != arg {
			check = func() bool { return savedModel(e.config) == arg }
			result = "Model selection saved."
		}
	case "Escape":
		req.Data = []byte{27}
		id, state, at := ccmsg.ReadSessionActivity(before.PID)
		if id == before.SessionID && (state == "busy" || state == "shell") {
			check = func() bool {
				current, status, changed := ccmsg.ReadSessionActivity(before.PID)
				return current == id && status == "idle" && changed.After(at)
			}
			result = "Session is idle after interrupt."
		}
	}
	reply, err := e.call(ctx, req)
	if err != nil || !reply.OK {
		return ptyFailure(reply, err, true)
	}
	confirmed := check != nil && waitForState(ctx, check)
	after, err := e.prove(ctx)
	if err == nil && req.Watch != "" && reply.Receipt == after.SessionID && after.SessionID != "" &&
		before.HolderProof == after.HolderProof && before.Epoch == after.Epoch && before.PID == after.PID && before.Process == after.Process &&
		(req.Watch == "compact" || before.SessionID != after.SessionID) {
		// При смене диалога процесс остаётся, но сокет нового диалога может отличаться.
		return relay.SessionResponse{OK: true, Outcome: "completed", Text: result}
	}
	if err != nil || before != after {
		return relay.SessionResponse{Outcome: "unknown", Text: "session changed after input; delivery is unknown"}
	}
	if confirmed {
		return relay.SessionResponse{OK: true, Outcome: "completed", Text: result}
	}
	if req.Watch == "clear" {
		return relay.SessionResponse{Outcome: "unconfirmed", Text: "Conversation reset not confirmed. Check the session before repeating it."}
	}
	return relay.SessionResponse{OK: true, Text: "input submitted; command completion is not confirmed", Outcome: "submitted"}
}

func waitForState(ctx context.Context, check func() bool) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for !check() {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
	return true
}
