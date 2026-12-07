//go:build linux

package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"brood.dev/go/brood/proxmox/guest"
)

func TestRuntimeUpdateWaitsForCurrentManifestAndIdle(t *testing.T) {
	ctx := context.Background()
	m := func(d string) guest.ArtifactManifest {
		return guest.ArtifactManifest{Artifacts: []guest.Artifact{{Name: "bro", Size: 1, SHA256: strings.Repeat(d, 64)}, {Name: "brood-guest", Size: 1, SHA256: strings.Repeat(d, 64)}, {Name: "claude", Size: 1, SHA256: strings.Repeat(d, 64)}}}
	}
	active, _ := m("a").ReleaseID()
	var stages, drains, resumes, activations int
	var busy, failStage, failActivation bool
	u := runtimeUpdater{running: active, stage: func(context.Context, guest.ArtifactManifest, guest.ArtifactDownload) error {
		stages++
		if failStage {
			return errors.New("transfer interrupted")
		}
		return nil
	}, drain: func() bool { drains++; return !busy }, resume: func() { resumes++ }, activate: func(context.Context, guest.ArtifactManifest) error {
		activations++
		if failActivation {
			return errors.New("not intact")
		}
		return nil
	}}
	check := func(d string) bool { t.Helper(); return u.check(ctx, m(d), nil) }
	if check("a") || stages != 0 || drains != 0 {
		t.Fatal("unchanged manifest disturbed runtime")
	}
	failStage = true
	if check("b") || drains != 0 || activations != 0 {
		t.Fatal("failed download disturbed runtime")
	}
	failStage = false
	if check("b") || drains != 0 {
		t.Fatal("activation without rechecking published manifest")
	}
	busy = true
	if check("b") || stages != 2 || activations != 0 {
		t.Fatal("busy session was interrupted or bundle downloaded again")
	}
	if check("c") || stages != 3 || activations != 0 {
		t.Fatal("obsolete staged bundle was activated")
	}
	busy = false
	failActivation = true
	if check("c") || resumes != 1 {
		t.Fatal("failed activation left runtime draining")
	}
	failActivation = false
	if check("c") || !check("c") || activations != 2 {
		t.Fatal("verified bundle not activated on retry")
	}
}
