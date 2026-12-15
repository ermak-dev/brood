package server

import (
	"context"
	"slices"
	"sync"
	"time"
)

type gateEntry struct {
	ready chan struct{}
	users int
}

type keyedGates struct {
	mu      sync.Mutex
	entries map[string]*gateEntry
}

// Единый порядок ключей не допускает взаимной блокировки. При отмене
// нужно освободить и уже взятые ключи, и ссылку на ожидаемый.
func (g *keyedGates) acquire(ctx context.Context, names ...string) (func(), error) {
	return g.acquireMeasured(ctx, nil, names...)
}

func (g *keyedGates) acquireMeasured(ctx context.Context, report func(string, time.Duration, bool), names ...string) (func(), error) {
	keys := append([]string(nil), names...)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	var releases []func()
	release := func() {
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
	}
	for _, key := range keys {
		g.mu.Lock()
		if g.entries == nil {
			g.entries = make(map[string]*gateEntry)
		}
		e := g.entries[key]
		if e == nil {
			e = &gateEntry{ready: make(chan struct{}, 1)}
			e.ready <- struct{}{}
			g.entries[key] = e
		}
		e.users++
		g.mu.Unlock()
		drop := func() {
			g.mu.Lock()
			e.users--
			if e.users == 0 {
				delete(g.entries, key)
			}
			g.mu.Unlock()
		}
		var start time.Time
		if report != nil {
			start = time.Now()
		}
		select {
		case <-e.ready:
			if report != nil {
				report(key, time.Since(start), false)
			}
			releases = append(releases, func() { e.ready <- struct{}{}; drop() })
		case <-ctx.Done():
			drop()
			release()
			if report != nil {
				report(key, time.Since(start), true)
			}
			return nil, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

type actorMessageScopeKey struct{}
type messageSubmissionKey struct{}

type messageSubmission struct {
	actors    []string
	authorize func(context.Context) error
}
