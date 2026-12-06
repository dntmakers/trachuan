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

func ReadVerifiedMemberBoundedStrict(ctx context.Context, dir, name, manifestHash string, maxManifestBytes, maxMemberBytes int64) (bool, string, []byte, error) {
	var data []byte
	listed, digest, err := StreamVerifiedMemberBoundedStrict(ctx, dir, name, manifestHash, maxManifestBytes, maxMemberBytes, func(r io.Reader) error {
		var readErr error
		data, readErr = io.ReadAll(r)
		return readErr
	})
	if err != nil {
		return false, "", nil, err
	}
	return listed, digest, data, nil
}

func StreamVerifiedMemberBoundedStrict(ctx context.Context, dir, name, manifestHash string, maxManifestBytes, maxMemberBytes int64, consume func(io.Reader) error) (bool, string, error) {
	if ctx == nil {
		return false, "", fmt.Errorf("missing context")
	}
	return streamVerifiedMemberBounded(ctx, dir, name, manifestHash, maxManifestBytes, maxMemberBytes, true, consume)
}

func StreamVerifiedMemberBounded(ctx context.Context, dir, name, manifestHash string, maxManifestBytes, maxMemberBytes int64, consume func(io.Reader) error) (bool, string, error) {
	return streamVerifiedMemberBounded(ctx, dir, name, manifestHash, maxManifestBytes, maxMemberBytes, false, consume)
}

func streamVerifiedMemberBounded(ctx context.Context, dir, name, manifestHash string, maxManifestBytes, maxMemberBytes int64, strict bool, consume func(io.Reader) error) (listed bool, digest string, err error) {
	if consume == nil || maxManifestBytes < 0 || maxManifestBytes == math.MaxInt64 || maxMemberBytes < 0 || maxMemberBytes == math.MaxInt64 || !filepath.IsLocal(name) || name == "." || filepath.Clean(name) == manifestName || strings.ContainsAny(name, "\n\r") {
		return false, "", fmt.Errorf("invalid artifact path, limit or consumer")
	}
	if err = ctx.Err(); err != nil {
		return false, "", err
	}
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return false, "", fmt.Errorf("open artifact directory: %w", err)
	}
	defer func() {
		err = errors.Join(err, unix.Close(fd))
		if err != nil {
			listed = false
			digest = ""
		}
	}()
	entries, err := readBoundedManifest(ctx, fd, manifestHash, maxManifestBytes, strict)
	if err != nil {
		return false, "", err
	}
	if strict {
		for member, value := range entries {
			if !capsuleDigest(value) || !filepath.IsLocal(member) || filepath.ToSlash(filepath.Clean(member)) != member || member == "." || member == manifestName || strings.ContainsAny(member, "\n\r") {
				return false, "", fmt.Errorf("invalid manifest entry %q", member)
			}
		}
	}
	expected, listed := entries[filepath.ToSlash(name)]
	parts := strings.Split(filepath.Clean(name), string(filepath.Separator))
	parent, err := unix.Dup(fd)
	if err != nil {
		return false, "", fmt.Errorf("duplicate artifact directory: %w", err)
	}
	for _, part := range parts[:len(parts)-1] {
		if err = ctx.Err(); err != nil {
			return false, "", errors.Join(err, unix.Close(parent))
		}
		next, openErr := unix.Openat(parent, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		closeErr := unix.Close(parent)
		if openErr != nil {
			if !listed && errors.Is(openErr, unix.ENOENT) && closeErr == nil {
				return false, "", nil
			}
			return false, "", errors.Join(fmt.Errorf("open artifact parent: %w", openErr), closeErr)
		}
		if closeErr != nil {
			return false, "", errors.Join(closeErr, unix.Close(next))
		}
		parent = next
	}
	defer func() {
		err = errors.Join(err, unix.Close(parent))
		if err != nil {
			listed = false
			digest = ""
		}
	}()
	leaf := parts[len(parts)-1]
	if !listed {
		var stat unix.Stat_t
		inspectErr := unix.Fstatat(parent, leaf, &stat, unix.AT_SYMLINK_NOFOLLOW)
		if inspectErr == nil {
			return false, "", fmt.Errorf("%w: %s", ErrUnlistedMember, name)
		}
		if !errors.Is(inspectErr, unix.ENOENT) {
			return false, "", fmt.Errorf("inspect %s: %w", name, inspectErr)
		}
		if err = ctx.Err(); err != nil {
			return false, "", err
		}
		return false, "", nil
	}
	if err = capsuleRead(ctx, parent, leaf, maxMemberBytes, expected, consume); err != nil {
		return false, "", fmt.Errorf("read %s: %w", name, err)
	}
	if err = ctx.Err(); err != nil {
		return false, "", err
	}
	return true, expected, nil
}

func readBoundedManifest(ctx context.Context, fd int, manifestHash string, limit int64, canonical bool) (map[string]string, error) {
	manifest, err := readBoundedDescriptor(ctx, fd, manifestName, limit)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if fmt.Sprintf("%x", sha256.Sum256(manifest)) != manifestHash {
		return nil, ErrManifestHashMismatch
	}
	entries, err := parseManifest(manifest)
	if err != nil {
		return nil, err
	}
	if canonical {
		lines := make([]string, 0, len(entries))
		for name, digest := range entries {
			lines = append(lines, fmt.Sprintf("%s  %s\n", digest, name))
		}
		sort.Strings(lines)
		if string(manifest) != strings.Join(lines, "") {
			return nil, fmt.Errorf("noncanonical artifact manifest")
		}
	}
	return entries, nil
}

func readBoundedDescriptor(ctx context.Context, dirfd int, name string, limit int64) (data []byte, err error) {
	fd, err := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer func() {
		err = errors.Join(err, f.Close())
		if err != nil {
			data = nil
		}
	}()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil, fmt.Errorf("not a regular file")
	}
	r := &boundedContextReader{ctx: ctx, r: io.LimitReader(f, limit+1)}
	data, err = io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file exceeds limit")
	}
	return data, nil
}

type boundedContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *boundedContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}
