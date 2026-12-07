//go:build linux

package guest

import (
	"context"
	"testing"
	"time"

	"brood.dev/go/brood/proxmox/guest/ccmsg"
	"brood.dev/go/brood/proxmox/relay"
)

func TestUpdateCheckUsesLiveWriterLease(t *testing.T) {
	now := time.Now()
	ctrl := NewTerminalController(nil)
	ctrl.now = func() time.Time { return now }
	var check func() bool
	registerUpdateWriterCheck(WithUpdateWriterCheck(context.Background(), func(f func() bool) { check = f }), ctrl)
	if check == nil {
		t.Fatal("writer check not registered")
	}
	ctrl.attachments["rw"] = &terminalAttachment{mode: "rw", last: now}
	if check() {
		t.Fatal("live writer was not protected")
	}
	now = now.Add(31 * time.Second)
	if !check() {
		t.Fatal("expired writer blocks forever")
	}
}
func TestUpdateReceiptOperationIsNotRemote(t *testing.T) {
	r := HandleSession(context.Background(), relay.SessionRequest{Caller: "server", Operation: updateReceiptOperation, Arguments: []byte(`[]`)})
	if r.OK || r.Text != "update receipts are local to the supervisor" {
		t.Fatal(r)
	}
}
func TestUpdateReceiptRemainsLocal(t *testing.T) {
	var got ccmsg.PeerReceipt
	want := ccmsg.PeerReceipt{SessionID: "session", MessageID: "message", SenderPID: 123}
	ctx := WithUpdateReceipt(context.Background(), &got)
	recordUpdateReceipt(ctx, want)
	if got != want {
		t.Fatal(got)
	}
}
