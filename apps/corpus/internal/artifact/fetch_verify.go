package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

func VerifyFetchBounded(ctx context.Context, dir, manifestHash string, maxManifestBytes int64) (members map[string]string, err error) {
	if ctx == nil || maxManifestBytes < -1 || maxManifestBytes == math.MaxInt64 {
		return nil, fmt.Errorf("invalid fetch verification input")
	}
	fd, err := extentOpenDir(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, unix.Close(fd))
		if err != nil {
			members = nil
		}
	}()
	raw, err := extentReadManifest(ctx, fd, maxManifestBytes)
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
	names := make([]string, 0, len(entries))
	lines := make([]string, 0, len(entries))
	for name, digest := range entries {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if !filepath.IsLocal(name) || filepath.ToSlash(filepath.Clean(name)) != name || name == "." || name == manifestName || strings.ContainsAny(name, "\n\r") || strings.ToLower(digest) != digest {
			return nil, fmt.Errorf("invalid fetch member %q", name)
		}
		names = append(names, name)
		lines = append(lines, digest+"  "+name+"\n")
	}
	sort.Strings(lines)
	sort.Strings(names)
	if strings.Join(lines, "") != string(raw) {
		return nil, fmt.Errorf("noncanonical fetch manifest")
	}
	seen := make(map[string]bool, len(entries))
	if err = verifyFetchDirectory(ctx, fd, "", entries, names, seen); err != nil {
		return nil, err
	}
	if len(seen) != len(entries) {
		return nil, fmt.Errorf("fetch artifact missing members")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}

func verifyFetchDirectory(ctx context.Context, fd int, prefix string, entries map[string]string, members []string, seen map[string]bool) (err error) {
	dup, err := unix.Dup(fd)
	if err != nil {
		return err
	}
	dir := os.NewFile(uintptr(dup), prefix)
	defer func() { err = errors.Join(err, dir.Close()) }()
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		names, readErr := dir.Readdirnames(64)
		for _, name := range names {
			if err = ctx.Err(); err != nil {
				return err
			}
			path := prefix + name
			if path == manifestName {
				continue
			}
			var stat unix.Stat_t
			if err = unix.Fstatat(fd, name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				return fmt.Errorf("inspect %s: %w", path, err)
			}
			if stat.Mode&unix.S_IFMT == unix.S_IFDIR {
				childPrefix := path + "/"
				index := sort.SearchStrings(members, childPrefix)
				if path != "files" && (index == len(members) || !strings.HasPrefix(members[index], childPrefix)) {
					return fmt.Errorf("unexpected fetch directory %q", path)
				}
				child, openErr := unix.Openat(fd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
				if openErr != nil {
					return fmt.Errorf("open %s: %w", path, openErr)
				}
				childErr := verifyFetchDirectory(ctx, child, childPrefix, entries, members, seen)
				if joined := errors.Join(childErr, unix.Close(child)); joined != nil {
					return joined
				}
				continue
			}
			digest, ok := entries[path]
			if !ok {
				return fmt.Errorf("%w: %s", ErrUnlistedMember, path)
			}
			if stat.Mode&unix.S_IFMT != unix.S_IFREG {
				return fmt.Errorf("fetch member %s is not regular", path)
			}
			if err = extentReadMember(ctx, fd, name, digest, -1, func(r io.Reader) error { _, copyErr := io.Copy(io.Discard, r); return copyErr }); err != nil {
				return fmt.Errorf("verify %s: %w", path, err)
			}
			seen[path] = true
		}
		if readErr == io.EOF {
			return ctx.Err()
		}
		if readErr != nil {
			return fmt.Errorf("read fetch directory: %w", readErr)
		}
	}
}
