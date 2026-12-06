package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	"golang.org/x/sys/unix"
)

type recheckMode int

const (
	recheckNone recheckMode = iota
	recheckStructure
	recheckContent
)

func VerifyArtifactBounded(ctx context.Context, dir, manifestHash string, maxManifestBytes int64, memberLimits map[string]int64) (err error) {
	if ctx == nil || !validBoundedLimit(maxManifestBytes) {
		return fmt.Errorf("invalid bounded verification input")
	}
	if err = validMemberLimits(memberLimits); err != nil {
		return err
	}
	fd, err := extentOpenDir(ctx, dir)
	if err != nil {
		return fmt.Errorf("open artifact directory: %w", err)
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	return verifyBoundedFD(ctx, fd, manifestHash, maxManifestBytes, memberLimits, false, nil, recheckNone)
}

func verifyBoundedFD(ctx context.Context, fd int, manifestHash string, manifestLimit int64, limits map[string]int64, exact bool, consume func(string, string, io.Reader) error, recheck recheckMode) error {
	entries, err := boundedManifest(ctx, fd, manifestHash, manifestLimit, limits, exact)
	if err != nil {
		return err
	}
	walk := newMemberWalk(entries, "", boundedContentVisit(ctx, limits, consume))
	if err = walk.run(ctx, fd, ""); err != nil {
		return err
	}
	if err = walk.complete(); err != nil {
		return err
	}
	if recheck != recheckNone {
		if _, err = boundedManifest(ctx, fd, manifestHash, manifestLimit, limits, exact); err != nil {
			return fmt.Errorf("recheck manifest: %w", err)
		}
		next := boundedStructureVisit(limits)
		if recheck == recheckContent {
			next = boundedContentVisit(ctx, limits, nil)
		}
		walk = newMemberWalk(entries, "", next)
		if err = walk.run(ctx, fd, ""); err != nil {
			return fmt.Errorf("recheck artifact members: %w", err)
		}
		if err = walk.complete(); err != nil {
			return fmt.Errorf("recheck artifact members: %w", err)
		}
	}
	return ctx.Err()
}

func boundedManifest(ctx context.Context, fd int, manifestHash string, manifestLimit int64, limits map[string]int64, exact bool) (map[string]string, error) {
	raw, err := extentReadManifest(ctx, fd, manifestLimit)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != manifestHash {
		return nil, ErrManifestHashMismatch
	}
	entries, err := parseManifest(raw)
	if err != nil {
		return nil, err
	}
	if err = strictManifestCheck(raw, entries); err != nil {
		return nil, err
	}
	for name := range entries {
		if _, ok := limits[name]; !ok {
			return nil, fmt.Errorf("unexpected manifest member %q", name)
		}
	}
	if exact {
		for name := range limits {
			if _, ok := entries[name]; !ok {
				return nil, fmt.Errorf("missing artifact member %s", name)
			}
		}
	}
	return entries, nil
}

func boundedContentVisit(ctx context.Context, limits map[string]int64, consume func(string, string, io.Reader) error) func(int, string, string, string) error {
	return func(dirfd int, name, path, digest string) error {
		read := func(r io.Reader) error { _, err := io.Copy(io.Discard, r); return err }
		if consume != nil {
			read = requireFullConsumption(func(r io.Reader) error { return consume(path, digest, r) })
		}
		return extentReadMember(ctx, dirfd, name, digest, limits[path], read)
	}
}

func boundedStructureVisit(limits map[string]int64) func(int, string, string, string) error {
	return func(dirfd int, name, path, _ string) error {
		f, size, err := extentOpenRegular(dirfd, name)
		if err != nil {
			return err
		}
		if size > limits[path] {
			err = fmt.Errorf("member exceeds limit")
		}
		return errors.Join(err, f.Close())
	}
}
