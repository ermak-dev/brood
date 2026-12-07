//go:build linux

package ccmsg

import (
	"bufio"
	"encoding/json"
	"os"
	"time"
)

// PeerReceipt identifies an individual frame, not its payload or credentials.
type PeerReceipt struct {
	SessionID string `json:"session"`
	MessageID string `json:"message"`
	SenderPID int    `json:"sender_pid"`
}

// UpdateReceiptsDone checks consumption in the same live session as the idle observation.
func UpdateReceiptsDone(s Session, receipts []PeerReceipt) bool {
	if os.Geteuid() != 1000 || s.Status != "idle" || !sessionUUID.MatchString(s.ID) || s.StatusUpdatedAtMsec <= 0 {
		return false
	}
	return updateReceiptsDone("/workspace/home/.claude/projects/-workspace-project/"+s.ID+".jsonl", s.ID, time.UnixMilli(int64(s.StatusUpdatedAtMsec)), receipts)
}

// Запись queued_command сама по себе может предшествовать поглощению очереди.
// Для неё нужен remove именно этого deliveryId, а для обоих вариантов —
// изменение состояния Claude на idle строго после потребления сообщения.
func updateReceiptsDone(path, session string, idle time.Time, receipts []PeerReceipt) bool {
	pending := make(map[PeerReceipt]bool, len(receipts))
	for _, r := range receipts {
		if !sessionUUID.MatchString(r.SessionID) || !sessionUUID.MatchString(r.MessageID) || r.SenderPID <= 0 {
			return false
		}
		if r.SessionID == session {
			pending[r] = true
		}
	}
	if len(pending) == 0 {
		return true
	}
	f, _ := openClaudeRecord(path)
	if f == nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), transcriptLine)
	queue := map[string]PeerReceipt{}
	for sc.Scan() {
		var v struct {
			Type, SessionID, Timestamp, Operation, Reason, DeliveryID string
			Origin                                                    peerOrigin
			Attachment                                                struct {
				Type       string
				DeliveryID string `json:"delivery_id"`
				Origin     peerOrigin
			}
		}
		if json.Unmarshal(sc.Bytes(), &v) != nil || v.SessionID != session {
			continue
		}
		stamp, err := time.Parse(time.RFC3339Nano, v.Timestamp)
		if err != nil || !stamp.Before(idle) {
			continue
		}
		o := v.Origin
		if v.Type == "attachment" {
			o = v.Attachment.Origin
		}
		key := PeerReceipt{session, o.MessageID, o.SenderPID}
		switch {
		case v.Type == "user" && o.Kind == "peer":
			delete(pending, key)
		case v.Type == "attachment" && v.Attachment.Type == "queued_command" && v.Attachment.DeliveryID != "" && o.Kind == "peer" && pending[key]:
			queue[v.Attachment.DeliveryID] = key
		case v.Type == "queue-operation" && v.Operation == "remove" && v.Reason == "absorbed_mid_turn":
			delete(pending, queue[v.DeliveryID])
			delete(queue, v.DeliveryID)
		}
		if len(pending) == 0 {
			return true
		}
	}
	return false
}
