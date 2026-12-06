package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func VerifyArtifactBoundedStream(ctx context.Context, dir, manifestHash string, maxManifestBytes int64, memberLimits map[string]int64, consume func(string, string, io.Reader) error) error {
	return verifyArtifactBoundedStream(ctx, dir, manifestHash, maxManifestBytes, memberLimits, false, consume)
}

func VerifyArtifactBoundedStreamFinal(ctx context.Context, dir, manifestHash string, maxManifestBytes int64, memberLimits map[string]int64, consume func(string, string, io.Reader) error) error {
	return verifyArtifactBoundedStream(ctx, dir, manifestHash, maxManifestBytes, memberLimits, true, consume)
}

func verifyArtifactBoundedStream(ctx context.Context, dir, manifestHash string, maxManifestBytes int64, memberLimits map[string]int64, verifyFinal bool, consume func(string, string, io.Reader) error) (err error) {
	if ctx == nil || consume == nil || maxManifestBytes < 0 || maxManifestBytes == math.MaxInt64 || len(memberLimits) == 0 {
		return fmt.Errorf("invalid streaming verification input")
	}
	for name, limit := range memberLimits {
		if limit < 0 || limit == math.MaxInt64 || !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." || name == manifestName || strings.ContainsAny(name, "\n\r") {
			return fmt.Errorf("invalid artifact member or limit %q", name)
		}
	}
	fd, err := capsuleOpenDir(ctx, dir)
	if err != nil {
		return fmt.Errorf("open artifact directory: %w", err)
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	entries, err := readBoundedManifest(ctx, fd, manifestHash, maxManifestBytes, true)
	if err != nil {
		return err
	}
	if len(entries) != len(memberLimits) {
		return fmt.Errorf("artifact member set differs")
	}
	for name := range memberLimits {
		digest, ok := entries[filepath.ToSlash(name)]
		if !ok {
			return fmt.Errorf("missing artifact member %s", name)
		}
		if !capsuleDigest(digest) {
			return fmt.Errorf("invalid artifact member digest %s", name)
		}
	}
	seen := make(map[string]bool, len(entries))
	if err = verifyBoundedDirectory(ctx, fd, "", entries, memberLimits, seen, true, consume); err != nil {
		return err
	}
	if len(seen) != len(entries) {
		return fmt.Errorf("artifact has missing members")
	}
	if _, err = readBoundedManifest(ctx, fd, manifestHash, maxManifestBytes, true); err != nil {
		return fmt.Errorf("recheck manifest: %w", err)
	}
	seen = make(map[string]bool, len(entries))
	if err = verifyBoundedDirectory(ctx, fd, "", entries, memberLimits, seen, verifyFinal, nil); err != nil {
		return fmt.Errorf("recheck artifact members: %w", err)
	}
	if len(seen) != len(entries) {
		return fmt.Errorf("artifact has missing members")
	}
	return ctx.Err()
}
