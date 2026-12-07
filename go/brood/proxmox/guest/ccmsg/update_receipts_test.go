//go:build linux

package ccmsg

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUpdateReceiptsRequireConsumedInputBeforeIdle(t *testing.T) {
	p := filepath.Join(t.TempDir(), "transcript")
	r := PeerReceipt{SessionID: testSession, MessageID: testMessage, SenderPID: 42}
	ts := "2026-01-02T03:04:05.001Z"
	changed, _ := time.Parse(time.RFC3339Nano, ts)
	add := `{"sessionId":"` + testSession + `","type":"attachment","timestamp":"` + ts + `","attachment":{"type":"queued_command","delivery_id":"q","origin":{"kind":"peer","msg_id":"` + testMessage + `","verifiedPeerPid":42}}}`
	rem := `{"sessionId":"` + testSession + `","type":"queue-operation","timestamp":"` + ts + `","operation":"remove","reason":"absorbed_mid_turn","deliveryId":"q"}`
	user := `{"sessionId":"` + testSession + `","type":"user","timestamp":"` + ts + `","origin":{"kind":"peer","msg_id":"` + testMessage + `","verifiedPeerPid":42}}`
	for _, tc := range []struct {
		s    string
		idle time.Time
		want bool
	}{{user, changed, false}, {user, changed.Add(time.Millisecond), true}, {add, changed.Add(time.Second), false}, {add + "\n" + rem, changed.Add(time.Second), true}, {rem, changed.Add(time.Second), false}} {
		if err := os.WriteFile(p, []byte(tc.s), 0600); err != nil {
			t.Fatal(err)
		}
		if got := updateReceiptsDone(p, testSession, tc.idle, []PeerReceipt{r}); got != tc.want {
			t.Fatalf("got %t want %t for %s", got, tc.want, tc.s)
		}
	}
}
