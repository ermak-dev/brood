//go:build linux

package main

import (
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"time"

	"brood.dev/go/brood/proxmox/guest"
	"brood.dev/go/brood/proxmox/guest/ccmsg"
	"brood.dev/go/brood/proxmox/relay"
)

// Номер приема меняется даже для запроса, который успел начаться И закончиться
// во время проверки idle. Одна проверка числа открытых операций этого не видит.
type updateGate struct {
	mu        sync.Mutex
	serial    uint64
	active    int
	draining  bool
	writers   map[uint64]func() bool
	receipts  []ccmsg.PeerReceipt
	uncertain bool
	prove     func(context.Context, []ccmsg.PeerReceipt) bool
}

func (g *updateGate) enter() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.draining {
		return false
	}
	g.serial++
	g.active++
	return true
}
func (g *updateGate) leave() { g.mu.Lock(); g.active--; g.mu.Unlock() }

func (g *updateGate) resume() { g.mu.Lock(); g.draining = false; g.mu.Unlock() }

func (g *updateGate) tryDrain(idle func() bool) bool {
	g.mu.Lock()
	if g.draining || g.active != 0 || g.uncertain {
		g.mu.Unlock()
		return false
	}
	serial := g.serial
	todo := slices.Clone(g.receipts)
	checks := make([]func() bool, 0, len(g.writers))
	for _, c := range g.writers {
		checks = append(checks, c)
	}
	g.mu.Unlock()
	if idle == nil || !idle() {
		return false
	}
	for _, c := range checks {
		if !c() {
			return false
		}
	}
	if len(todo) > 0 && !g.proveReceipts(context.Background(), todo) {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.draining || g.serial != serial || g.active != 0 {
		return false
	}
	g.draining = true
	return true
}
func (g *updateGate) proveReceipts(parent context.Context, p []ccmsg.PeerReceipt) bool {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	if g.prove != nil {
		return g.prove(ctx, p)
	}
	return guest.UpdateReceiptsDone(ctx, p)
}

// Потерянная квитанция или слишком много неразрешённых сообщений отменяют
// автообновление, а не приём новых задач. Подтверждённый restart Claude
// освобождает старую очередь; неизвестный исход рестарта этого не делает.
func (g *updateGate) remember(r ccmsg.PeerReceipt) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.uncertain {
		return
	}
	if r.MessageID == "" || r.SessionID == "" || r.SenderPID <= 0 || len(g.receipts) >= 256 {
		g.uncertain = true
		return
	}
	g.receipts = append(g.receipts, r)
}

// Даже без нового релиза квитанции надо убирать во время простоя, а не
// во время следующей доставки, когда сессия чаще всего опять занята.
func (g *updateGate) reap(connection context.Context) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-connection.Done():
			return
		case <-timer.C:
		}
		g.mu.Lock()
		if g.uncertain || len(g.receipts) < 32 {
			g.mu.Unlock()
			continue
		}
		p := slices.Clone(g.receipts)
		g.mu.Unlock()
		if !g.proveReceipts(connection, p) {
			continue
		}
		g.mu.Lock()
		if len(g.receipts) >= len(p) && slices.Equal(g.receipts[:len(p)], p) {
			g.receipts = slices.Delete(g.receipts, 0, len(p))
		}
		g.mu.Unlock()
	}
}

func (g *updateGate) session(call func(context.Context, relay.SessionRequest) relay.SessionResponse) func(context.Context, relay.SessionRequest) relay.SessionResponse {
	if call == nil {
		return nil
	}
	return func(ctx context.Context, r relay.SessionRequest) relay.SessionResponse {
		if !g.enter() {
			return relay.SessionResponse{Text: "agent is updating; session was not changed", Outcome: "failed"}
		}
		defer g.leave()
		g.mu.Lock()
		serial := g.serial
		alone := g.active == 1
		g.mu.Unlock()
		response := call(ctx, r)
		if r.Operation == "restart" && response.OK && alone {
			g.mu.Lock()
			if g.serial == serial {
				g.uncertain = false
				g.receipts = nil
			}
			g.mu.Unlock()
		}
		return response
	}
}

func (g *updateGate) wrap(c *relay.ClientConfig) {
	if recv := c.HandleMessage; recv != nil {
		c.HandleMessage = func(ctx context.Context, req relay.MessageRequest) relay.MessageResponse {
			if !g.enter() {
				return relay.MessageResponse{NotSent: true, Verdict: relay.UpdateNotSentVerdict}
			}
			defer g.leave()
			var peer ccmsg.PeerReceipt
			r := recv(guest.WithUpdateReceipt(ctx, &peer), req)
			if !req.Replay && !r.Duplicate && !r.NotSent {
				g.remember(peer)
			}
			return r
		}
	}
	c.Session = g.session(c.Session)
	if factory := c.SessionFactory; factory != nil {
		c.SessionFactory = func(connection context.Context) func(context.Context, relay.SessionRequest) relay.SessionResponse {
			bind := func(check func() bool) {
				g.mu.Lock()
				if g.writers == nil {
					g.writers = make(map[uint64]func() bool)
				}
				g.serial++
				key := g.serial
				g.writers[key] = check
				g.mu.Unlock()
				context.AfterFunc(connection, func() { g.mu.Lock(); delete(g.writers, key); g.mu.Unlock() })
			}
			go g.reap(connection)
			return g.session(factory(guest.WithUpdateWriterCheck(connection, bind)))
		}
	}
	if dial := c.DialTarget; dial != nil {
		c.DialTarget = func(ctx context.Context) (net.Conn, error) {
			if !g.enter() {
				return nil, errors.New("agent is updating; terminal not opened")
			}
			conn, err := dial(ctx)
			if err != nil {
				g.leave()
				return nil, err
			}
			return &updateConn{Conn: conn, release: g.leave}, nil
		}
	}
	if bind := c.OnSwarmSession; bind != nil {
		c.OnSwarmSession = func(ctx context.Context, send relay.SwarmCaller) {
			bind(ctx, func(ctx context.Context, r relay.SwarmRequest) relay.SwarmResponse {
				if !g.enter() {
					return relay.SwarmResponse{Text: "agent is updating; command not sent"}
				}
				defer g.leave()
				return send(ctx, r)
			})
		}
	}
}

type updateConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (w *updateConn) Close() error { err := w.Conn.Close(); w.once.Do(w.release); return err }
func (w *updateConn) CloseWrite() error {
	if c, ok := w.Conn.(interface{ CloseWrite() error }); ok {
		return c.CloseWrite()
	}
	return w.Close()
}
