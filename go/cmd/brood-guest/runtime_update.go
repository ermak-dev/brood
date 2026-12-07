//go:build linux

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"time"

	"brood.dev/go/brood/proxmox/guest"
	"brood.dev/go/brood/proxmox/guest/releaseid"
	"brood.dev/go/brood/proxmox/relay"
)

func runGuestUpdates(ctx context.Context, cfg relay.ClientConfig, gate *updateGate, connected <-chan struct{}) bool {
	running := releaseid.Running()
	if running == "" {
		return false
	}
	idle := func() bool {
		resp := guest.HandleSession(ctx, relay.SessionRequest{Operation: relay.StatusOperation, Caller: "supervisor", Arguments: json.RawMessage(`{"session_only":true}`)})
		var status relay.AgentStatus
		return resp.OK && json.Unmarshal([]byte(resp.Text), &status) == nil && status.ReleaseID == running && status.Session == relay.SessionIdle
	}
	u := runtimeUpdater{running: running, stage: func(ctx context.Context, m guest.ArtifactManifest, d guest.ArtifactDownload) error {
		err := stageRelease(ctx, artifactRoot, m, d)
		if err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "guest update: could not stage release; current session unchanged")
		}
		return err
	}, activate: func(ctx context.Context, m guest.ArtifactManifest) error {
		err := activateStagedRelease(ctx, artifactRoot, m)
		if err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "guest update: could not activate verified release; current session unchanged")
		}
		return err
	}, drain: func() bool { return gate.tryDrain(idle) }, resume: gate.resume}
	delay := func() time.Duration { return time.Minute + time.Duration(rand.Int64N(int64(30*time.Second))) }
	timer := time.NewTimer(delay())
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-connected:
		case <-timer.C:
		}
		switched := false
		_ = guest.FetchArtifacts(ctx, cfg, func(fetchCtx context.Context, m guest.ArtifactManifest, d guest.ArtifactDownload) error {
			switched = u.check(fetchCtx, m, d)
			return nil
		})
		if switched {
			fmt.Fprintln(os.Stderr, "guest update: verified release activated; restarting service")
			return true
		}
		timer.Reset(delay())
	}
}

type runtimeUpdater struct {
	running, prepared string
	stage             guest.ArtifactRelease
	drain             func() bool
	resume            func()
	activate          func(context.Context, guest.ArtifactManifest) error
}

// Загрузка может занять минуты. Активируем только после второго чтения
// манифеста, чтобы занятый агент не перешёл на уже отменённый выпуск.
func (u *runtimeUpdater) check(ctx context.Context, manifest guest.ArtifactManifest, download guest.ArtifactDownload) bool {
	id, err := manifest.ReleaseID()
	if err != nil || ctx.Err() != nil || u.running == "" {
		return false
	}
	if id == u.running {
		u.prepared = ""
		return false
	}
	if id != u.prepared {
		u.prepared = ""
		if err := u.stage(ctx, manifest, download); err == nil {
			u.prepared = id
		}
		return false
	}
	if !u.drain() {
		return false
	}
	if err := u.activate(ctx, manifest); err != nil {
		u.prepared = ""
		u.resume()
		return false
	}
	return true
}
