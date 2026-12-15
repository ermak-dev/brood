package command

import (
	"encoding/json"
	"time"
)

var sendSpec = spec("send", "Send a message to an agent, or to the human owner of the swarm with to=operator (saved in their inbox; Telegram notification is optional). Agent delivery: rejected means not sent; queued means do not resend; delivered confirms receipt, not task completion; unknown means check tail before resending. wait_seconds waits for idle, not an answer. With to=operator, pass artifact_version_id to tie replies to that exact artifact version. In guest mode, send one local file or photo to operator with message as the caption, without waiting or attaching an artifact.", false, false, true,
	requiredText("to"), requiredText("message"), integer("wait_seconds", 0, 0, 300), Arg{Name: "artifact_version_id", Type: "string", MaxLength: 64},
	Arg{Name: "file", Type: "string", MaxLength: 4096, Description: "Guest path to a document (up to 10 MiB)."},
	Arg{Name: "photo", Type: "string", MaxLength: 4096, Description: "Guest path to a JPEG or PNG (up to 10 MiB)."})

// DeliveryOutcome describes message delivery, never completion of the requested work.
type DeliveryOutcome string

const (
	DeliveryRejected = "rejected"
	DeliveryQueued   = "queued"
	Delivered        = "delivered"
	DeliveryUnknown  = "unknown"
)

// DeliveryUnconfirmed reports a non-successful send, not permission to retry.
func (r Result) DeliveryUnconfirmed() bool {
	return r.Outcome == DeliveryRejected || r.Outcome == DeliveryQueued || r.Outcome == DeliveryUnknown
}

// AgentSend excludes the separate guest-to-operator notification channel.
func AgentSend(tool string, args json.RawMessage) bool {
	if tool != "send" {
		return false
	}
	var target struct{ To string }
	return json.Unmarshal(args, &target) == nil && target.To != "operator"
}

// GuestSendOutcome translates older swarm replies without interpreting their text.
func GuestSendOutcome(ok bool, outcome string) string {
	switch outcome {
	case "", "confirmed", "completed", Delivered:
		if ok {
			return Delivered
		}
		return DeliveryUnknown
	case DeliveryRejected, DeliveryQueued, "accepted":
		return outcome
	}
	return DeliveryUnknown
}

// ReceiptWait is how long the recipient guest waits for the Claude Code
// delivery receipt when a message does not wait for idle (wait 0, #260).
// Claude Code confirms a message after it is accepted by the session, not
// at once, so a short wait reports a delivered message as unconfirmed. The
// limit also bounds how long an operator answer holds its request.
const ReceiptWait = 15 * time.Second

// ReplyWait is how long the recipient guest waits after the message write:
// the delivery receipt up to ReceiptWait without an idle wait, otherwise up
// to wait seconds for idle, as before.
func ReplyWait(wait int) time.Duration {
	if wait <= 0 {
		return ReceiptWait
	}
	return time.Duration(wait) * time.Second
}

// CallTimeout bounds one guest command call at every hop of its channel
// (MCP adapter, bro --guest, guest broker, relay on both ends, server): the
// reply wait plus 15 seconds for the helper start, transfer and verdict. The
// recipient guest answers within ReplyWait plus 10 seconds.
func CallTimeout(wait int) time.Duration {
	return ReplyWait(wait) + 15*time.Second
}
