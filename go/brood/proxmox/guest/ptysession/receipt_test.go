//go:build linux

package ptysession

import "testing"

func TestClearReceiptBoundToTransition(t *testing.T) {
	for _, tc := range []struct{ name, epoch, reason, old, source, next, want string }{
		{"paired", "current", "clear", "old", "clear", "new", "new"},
		{"retired process", "old-epoch", "clear", "old", "clear", "new", ""},
		{"unrelated end", "current", "clear", "other", "clear", "new", ""},
		{"exit", "current", "logout", "old", "clear", "new", ""},
		{"resume", "current", "clear", "old", "resume", "new", ""},
		{"same session", "current", "clear", "old", "clear", "old", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &sessionWatch{source: "clear", previous: "old", done: make(chan struct{})}
			h := Host{config: Config{OnSessionEvent: func(SessionEvent) {}}, current: &child{state: State{Running: true, Epoch: "current"}, watch: w}}
			h.sessionHookLocked(&SessionHook{Epoch: tc.epoch, Signal: "end", SessionID: tc.old, Reason: tc.reason})
			h.sessionHookLocked(&SessionHook{Epoch: "current", Signal: "start", Source: tc.source, SessionID: tc.next})
			h.sessionHookLocked(&SessionHook{Epoch: "current", Signal: "start", Source: "clear", SessionID: "late"})
			if w.receipt != tc.want || w.done != nil {
				t.Fatalf("unexpected receipt: %+v", w)
			}
		})
	}
}
