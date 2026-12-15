//go:build linux

package ptysession

import "time"

// События приходят по отдельным соединениям. Один ввод может получить
// только одну квитанцию от того же процесса до следующего ввода.
type sessionWatch struct {
	source, previous string
	ended            bool
	done             chan struct{}
	receipt          string
}

func (w *sessionWatch) observe(event *SessionHook) {
	if w == nil || w.done == nil {
		return
	}
	if event.Signal == "end" && event.Reason == "clear" && event.SessionID == w.previous {
		w.ended = true
		return
	}
	if event.Signal != "start" {
		return
	}
	if event.Source == w.source && (w.source != "clear" || w.ended && event.SessionID != w.previous) {
		w.receipt = event.SessionID
	}
	w.finish()
}

func (w *sessionWatch) finish() {
	if w != nil && w.done != nil {
		close(w.done)
		w.done = nil
	}
}

func (h *Host) awaitReceiptLocked(p *child, w *sessionWatch) Reply {
	done := w.done
	h.mu.Unlock()
	select {
	case <-done:
	case <-p.done:
	case <-time.After(3 * time.Second):
	}
	h.mu.Lock()
	r := h.replyLocked()
	if p.watch == w {
		p.watch = nil
		if h.current == p && r.State.Running && !p.stopping {
			r.Receipt = w.receipt
		}
	}
	return r
}
