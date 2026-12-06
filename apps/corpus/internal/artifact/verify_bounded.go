package artifact

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func VerifyArtifactBounded(ctx context.Context, dir, manifestHash string, maxManifestBytes int64, memberLimits map[string]int64) (err error) {
	if maxManifestBytes < 0 || maxManifestBytes == math.MaxInt64 {
		return fmt.Errorf("invalid manifest limit")
	}
	for name, limit := range memberLimits {
		if limit < 0 || limit == math.MaxInt64 || !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." || name == manifestName || strings.ContainsAny(name, "\n\r") {
			return fmt.Errorf("invalid artifact member or limit %q", name)
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open artifact directory: %w", err)
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	entries, err := readBoundedManifest(ctx, fd, manifestHash, maxManifestBytes, true)
	if err != nil {
		return err
	}
	for name := range entries {
		if _, ok := memberLimits[name]; !ok {
			return fmt.Errorf("unexpected manifest member %q", name)
		}
	}
	seen := make(map[string]bool, len(entries))
	if err = verifyBoundedDirectory(ctx, fd, "", entries, memberLimits, seen, true, nil); err != nil {
		return err
	}
	if len(seen) != len(entries) {
		return fmt.Errorf("artifact has missing members")
	}
	return ctx.Err()
}

func verifyBoundedDirectory(ctx context.Context, dirfd int, prefix string, entries map[string]string, limits map[string]int64, seen map[string]bool, verifyContent bool, consume func(string, string, io.Reader) error) (err error) {
	dup, err := unix.Openat(dirfd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	dir := os.NewFile(uintptr(dup), prefix)
	defer func() { err = errors.Join(err, dir.Close()) }()
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		names, readErr := dir.Readdirnames(128)
		for _, name := range names {
			path := prefix + name
			if path == manifestName {
				continue
			}
			var stat unix.Stat_t
			if err = unix.Fstatat(dirfd, name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				return fmt.Errorf("inspect %s: %w", path, err)
			}
			if stat.Mode&unix.S_IFMT == unix.S_IFDIR {
				childPrefix := path + "/"
				allowed := false
				for member := range entries {
					if strings.HasPrefix(member, childPrefix) {
						allowed = true
						break
					}
				}
				if !allowed {
					return fmt.Errorf("unexpected artifact directory %q", path)
				}
				child, openErr := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
				if openErr != nil {
					return fmt.Errorf("open directory %s: %w", path, openErr)
				}
				childErr := verifyBoundedDirectory(ctx, child, childPrefix, entries, limits, seen, verifyContent, consume)
				if joined := errors.Join(childErr, unix.Close(child)); joined != nil {
					return joined
				}
				continue
			}
			digest, ok := entries[path]
			if !ok {
				return fmt.Errorf("%w: %s", ErrUnlistedMember, path)
			}
			if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Size < 0 || stat.Size > limits[path] {
				return fmt.Errorf("artifact member %s has invalid type or size", path)
			}
			if verifyContent {
				read := func(r io.Reader) error {
					if consume != nil {
						return consume(path, digest, r)
					}
					_, copyErr := io.Copy(io.Discard, r)
					return copyErr
				}
				if err = capsuleRead(ctx, dirfd, name, limits[path], digest, read); err != nil {
					return fmt.Errorf("verify %s: %w", path, err)
				}
			}
			seen[path] = true
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("read artifact directory: %w", readErr)
		}
	}
}
