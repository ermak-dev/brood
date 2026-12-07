//go:build linux

package guest

import (
	"brood.dev/go/brood/proxmox/guest/ccmsg"
	"brood.dev/go/brood/proxmox/relay"
	"context"
	"encoding/json"
)

type updateReceiptKey struct{}

// WithUpdateReceipt captures helper metadata locally, never in the wire response.
func WithUpdateReceipt(ctx context.Context, r *ccmsg.PeerReceipt) context.Context {
	return context.WithValue(ctx, updateReceiptKey{}, r)
}
func recordUpdateReceipt(ctx context.Context, r ccmsg.PeerReceipt) {
	if target, _ := ctx.Value(updateReceiptKey{}).(*ccmsg.PeerReceipt); target != nil {
		*target = r
	}
}

type localMessageResult struct {
	relay.MessageResponse
	Receipt ccmsg.PeerReceipt `json:"local_receipt"`
}

// ReceiveLocalMessage returns both the wire receipt and the private update fence.
func ReceiveLocalMessage(ctx context.Context, req relay.MessageRequest) localMessageResult {
	var out localMessageResult
	out.MessageResponse = ReceiveMessage(WithUpdateReceipt(ctx, &out.Receipt), req)
	return out
}

const updateReceiptOperation = "update_receipts"

// UpdateReceiptsDone runs the transcript check under the session owner's UID.
func UpdateReceiptsDone(ctx context.Context, receipts []ccmsg.PeerReceipt) bool {
	args, err := json.Marshal(receipts)
	if err != nil {
		return false
	}
	r := runSessionHelper(ctx, relay.SessionRequest{Caller: "supervisor", Operation: updateReceiptOperation, Arguments: args})
	return r.OK && r.Text == "consumed"
}
func checkUpdateReceipts(ctx context.Context, args []byte) relay.SessionResponse {
	var receipts []ccmsg.PeerReceipt
	if json.Unmarshal(args, &receipts) != nil || len(receipts) > 256 {
		return terminalFailure("invalid update receipts")
	}
	s, err := liveProjectSession(ctx)
	if err != nil || !ccmsg.UpdateReceiptsDone(s, receipts) {
		return terminalFailure("session has no idle receipt after the submitted work")
	}
	return relay.SessionResponse{OK: true, Text: "consumed", Outcome: "complete"}
}

type updateWriterKey struct{}

// WithUpdateWriterCheck registers the connection's authoritative writer leases.
func WithUpdateWriterCheck(ctx context.Context, register func(func() bool)) context.Context {
	return context.WithValue(ctx, updateWriterKey{}, register)
}
func registerUpdateWriterCheck(ctx context.Context, c *TerminalController) {
	if register, _ := ctx.Value(updateWriterKey{}).(func(func() bool)); register != nil {
		register(func() bool {
			c.mu.Lock()
			defer c.mu.Unlock()
			return !c.writerActiveLocked()
		})
	}
}
