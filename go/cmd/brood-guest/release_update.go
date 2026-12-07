//go:build linux

package main

import (
	"context"

	"brood.dev/go/brood/proxmox/guest"
)

func stageRelease(ctx context.Context, root string, manifest guest.ArtifactManifest, download guest.ArtifactDownload) error {
	return withRunningRelease(ctx, root, manifest, func(s *releaseStore, id, current string) error {
		previous := releaseLink(s.root, previousName)
		if err := s.collect(id, current, previous); err != nil {
			return err
		}
		// ensure удаляет повреждённый каталог. Ни работающий набор, ни цель
		// отката нельзя ремонтировать на месте, пока сессия использует bin.
		if id == current || id == previous || download == nil {
			if !s.intact(id, manifest) {
				return errReleaseDownload
			}
			return nil
		}
		return s.ensure(ctx, id, manifest, download)
	})
}

func activateStagedRelease(ctx context.Context, root string, manifest guest.ArtifactManifest) error {
	return withRunningRelease(ctx, root, manifest, func(s *releaseStore, id, current string) error {
		if !s.intact(id, manifest) {
			return errReleaseDownload
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return s.activate(id, current)
	})
}

func withRunningRelease(ctx context.Context, root string, manifest guest.ArtifactManifest, apply func(*releaseStore, string, string) error) error {
	id, err := manifest.ReleaseID()
	if err != nil {
		return errReleaseManifest
	}
	s, err := openReleaseStore(ctx, root)
	if err != nil {
		return err
	}
	defer s.close()
	if err := ctx.Err(); err != nil {
		return err
	}
	// current() у bootstrap может отодвинуть плоский каталог bin. У runtime
	// допустима только уже опубликованная ссылка; иначе ничего не переключаем.
	current := releaseLink(s.root, binName)
	if current == "" {
		return errReleaseUnsafe
	}
	return apply(s, id, current)
}
