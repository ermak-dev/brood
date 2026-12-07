//go:build linux

package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"brood.dev/go/brood/proxmox/guest"
)

// Загрузка в работающей сессии не может менять bin, даже при откате на previous.
func TestStageReleaseUntilActivation(t *testing.T) {
	ctx, root := context.Background(), newRoot(t)
	a, b := newReleaseSet("previous"), newReleaseSet("running")
	mustStart(t, root, &fakeServer{set: a})
	mustStart(t, root, &fakeServer{set: b})
	var staged releaseSet
	for _, tag := range []string{"candidate1", "candidate2"} {
		staged = newReleaseSet(tag)
		server := &fakeServer{set: staged}
		if err := stageRelease(ctx, root, staged.manifest(), server.download); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(server.downloads, releaseNames) {
			t.Fatalf("downloaded %v", server.downloads)
		}
		server.forbid = t
		if err := stageRelease(ctx, root, staged.manifest(), server.download); err != nil {
			t.Fatal(err)
		}
		assertActive(t, root, b)
		if p := linkTarget(t, filepath.Join(root, "previous")); p != "releases/"+a.id(t) {
			t.Fatalf("previous: %q", p)
		}
		if entries := releaseEntries(t, root); !slices.Equal(entries, sortedIDs(t, a, b, staged)) {
			t.Fatalf("releases: %v", entries)
		}
	}
	for range 2 {
		if err := activateStagedRelease(ctx, root, staged.manifest()); err != nil {
			t.Fatal(err)
		}
		assertActive(t, root, staged)
		if p := linkTarget(t, filepath.Join(root, "previous")); p != "releases/"+b.id(t) {
			t.Fatalf("previous: %q", p)
		}
	}
	mustStart(t, root, &fakeServer{set: staged, forbid: t})
}

func TestStageReleaseFailedUpdateKeepsRunningSet(t *testing.T) {
	ctx, root := context.Background(), newRoot(t)
	a, b := newReleaseSet("active"), newReleaseSet("next")
	mustStart(t, root, &fakeServer{set: a})
	if err := activateStagedRelease(ctx, root, b.manifest()); err == nil {
		t.Fatal("activated unprepared release")
	}
	server := &fakeServer{set: b, broken: "claude"}
	if err := stageRelease(ctx, root, b.manifest(), server.download); !errors.Is(err, errReleaseDownload) {
		t.Fatalf("broken download: %v", err)
	}
	server.broken = ""
	if err := stageRelease(ctx, root, b.manifest(), server.download); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "releases", b.id(t), "bro"), "damaged")
	if err := activateStagedRelease(ctx, root, b.manifest()); err == nil {
		t.Fatal("activated damaged release")
	}
	if p := linkTarget(t, filepath.Join(root, "previous")); p != "" {
		t.Fatalf("previous: %q", p)
	}
	assertActive(t, root, a)
	if err := stageRelease(ctx, root, guest.ArtifactManifest{}, server.download); !errors.Is(err, errReleaseManifest) {
		t.Fatalf("empty manifest: %v", err)
	}
}

func TestStageReleaseNeverRepairsProtectedSets(t *testing.T) {
	ctx, root := context.Background(), newRoot(t)
	a, b := newReleaseSet("previous"), newReleaseSet("active")
	mustStart(t, root, &fakeServer{set: a})
	mustStart(t, root, &fakeServer{set: b})
	for _, set := range []releaseSet{a, b} {
		file := filepath.Join(root, "releases", set.id(t), "claude")
		writeFile(t, file, "corrupt")
		before := inode(t, file)
		if err := stageRelease(ctx, root, set.manifest(), (&fakeServer{set: set, forbid: t}).download); err == nil {
			t.Fatal("damaged protected set accepted")
		}
		if inode(t, file) != before {
			t.Fatal("protected artifact replaced")
		}
	}
}
