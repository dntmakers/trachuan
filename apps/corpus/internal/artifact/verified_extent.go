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
	"strings"

	"golang.org/x/sys/unix"
)

func ReadVerifiedMemberBounded(ctx context.Context, dir, name, manifestHash string, maxManifestBytes, maxMemberBytes int64) (bool, string, []byte, error) {
	if maxMemberBytes < -1 || maxMemberBytes == math.MaxInt64 {
		return false, "", nil, fmt.Errorf("invalid member limit")
	}
	var data []byte
	listed, digest, err := streamVerifiedExtent(ctx, dir, name, manifestHash, maxManifestBytes, maxMemberBytes, func(r io.Reader) error {
		var readErr error
		data, readErr = io.ReadAll(r)
		return readErr
	})
	if err != nil {
		return false, "", nil, err
	}
	return listed, digest, data, nil
}

func StreamVerifiedMemberExtent(ctx context.Context, dir, name, manifestHash string, maxManifestBytes int64, consume func(io.Reader) error) (bool, string, error) {
	return streamVerifiedExtent(ctx, dir, name, manifestHash, maxManifestBytes, -1, consume)
}

func streamVerifiedExtent(ctx context.Context, dir, name, manifestHash string, manifestLimit, memberLimit int64, consume func(io.Reader) error) (bool, string, error) {
	return streamVerifiedExtentChecked(ctx, dir, name, manifestHash, manifestLimit, memberLimit, nil, consume)
}

func streamVerifiedExtentChecked(ctx context.Context, dir, name, manifestHash string, manifestLimit, memberLimit int64, check func([]byte, map[string]string) error, consume func(io.Reader) error) (listed bool, digest string, err error) {
	if ctx == nil || consume == nil || manifestLimit < -1 || manifestLimit == math.MaxInt64 || !filepath.IsLocal(name) || name == "." || filepath.Clean(name) == manifestName || strings.ContainsAny(name, "\n\r") {
		return false, "", fmt.Errorf("invalid artifact input")
	}
	if err = ctx.Err(); err != nil {
		return false, "", err
	}
	for _, part := range strings.Split(name, string(filepath.Separator)) {
		if part == "" || part == "." || part == ".." {
			return false, "", fmt.Errorf("invalid artifact member path")
		}
	}
	fd, err := extentOpenDir(ctx, dir)
	if err != nil {
		return false, "", fmt.Errorf("open artifact directory: %w", err)
	}
	defer func() {
		err = errors.Join(err, unix.Close(fd))
		if err != nil {
			listed, digest = false, ""
		}
	}()
	manifest, err := extentReadManifest(ctx, fd, manifestLimit)
	if err != nil {
		return false, "", err
	}
	if fmt.Sprintf("%x", sha256.Sum256(manifest)) != manifestHash {
		return false, "", ErrManifestHashMismatch
	}
	entries, err := parseManifest(manifest)
	if err != nil {
		return false, "", err
	}
	if check != nil {
		if err = check(manifest, entries); err != nil {
			return false, "", err
		}
	}
	expected, listed := entries[filepath.ToSlash(name)]
	parts := strings.Split(filepath.Clean(name), string(filepath.Separator))
	parent, err := unix.Dup(fd)
	if err != nil {
		return false, "", err
	}
	for _, part := range parts[:len(parts)-1] {
		if err = ctx.Err(); err != nil {
			return false, "", errors.Join(err, unix.Close(parent))
		}
		next, openErr := unix.Openat(parent, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		closeErr := unix.Close(parent)
		if openErr != nil {
			if !listed && errors.Is(openErr, unix.ENOENT) && closeErr == nil {
				return false, "", ctx.Err()
			}
			return false, "", errors.Join(openErr, closeErr)
		}
		if closeErr != nil {
			return false, "", errors.Join(closeErr, unix.Close(next))
		}
		parent = next
	}
	defer func() {
		err = errors.Join(err, unix.Close(parent))
		if err != nil {
			listed, digest = false, ""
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
			return false, "", inspectErr
		}
		return false, "", ctx.Err()
	}
	if err = extentReadMember(ctx, parent, leaf, expected, memberLimit, consume); err != nil {
		return false, "", fmt.Errorf("verify %s: %w", name, err)
	}
	if err = ctx.Err(); err != nil {
		return false, "", err
	}
	return true, expected, nil
}

func extentOpenDir(ctx context.Context, path string) (int, error) {
	if path == "" {
		return -1, fmt.Errorf("empty artifact directory")
	}
	root := "."
	if filepath.IsAbs(path) {
		root = string(filepath.Separator)
	}
	flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Open(root, flags, 0)
	if err != nil {
		return -1, err
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return -1, errors.Join(fmt.Errorf("parent component in artifact directory"), unix.Close(fd))
		}
		if err = ctx.Err(); err != nil {
			return -1, errors.Join(err, unix.Close(fd))
		}
		next, openErr := unix.Openat(fd, part, flags, 0)
		closeErr := unix.Close(fd)
		if openErr != nil {
			return -1, errors.Join(openErr, closeErr)
		}
		if closeErr != nil {
			return -1, errors.Join(closeErr, unix.Close(next))
		}
		fd = next
	}
	if err = ctx.Err(); err != nil {
		return -1, errors.Join(err, unix.Close(fd))
	}
	return fd, nil
}

func extentOpenRegular(dirfd int, name string) (*os.File, int64, error) {
	fd, err := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, 0, err
	}
	f := os.NewFile(uintptr(fd), name)
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Size < 0 || stat.Size == math.MaxInt64 {
		return nil, 0, errors.Join(fmt.Errorf("invalid regular file"), err, f.Close())
	}
	return f, stat.Size, nil
}

func extentReadManifest(ctx context.Context, dirfd int, limit int64) (data []byte, err error) {
	f, size, err := extentOpenRegular(dirfd, manifestName)
	if err != nil {
		return nil, fmt.Errorf("open manifest: %w", err)
	}
	defer func() {
		err = errors.Join(err, f.Close())
		if err != nil {
			data = nil
		}
	}()
	if limit >= 0 && size > limit {
		return nil, fmt.Errorf("manifest exceeds limit")
	}
	data, err = io.ReadAll(&extentContextReader{ctx: ctx, r: io.LimitReader(f, size+1)})
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != size {
		return nil, fmt.Errorf("manifest extent changed")
	}
	var final unix.Stat_t
	if err = unix.Fstat(int(f.Fd()), &final); err != nil {
		return nil, err
	}
	if final.Size != size {
		return nil, fmt.Errorf("manifest extent changed")
	}
	return data, ctx.Err()
}

type extentContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *extentContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(p)
	if cancel := r.ctx.Err(); cancel != nil {
		return n, cancel
	}
	return n, err
}

func extentReadMember(ctx context.Context, dirfd int, name, expected string, limit int64, consume func(io.Reader) error) (err error) {
	f, size, err := extentOpenRegular(dirfd, name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if limit >= 0 && size > limit {
		return fmt.Errorf("member exceeds limit")
	}
	h := sha256.New()
	reader := &extentContextReader{ctx: ctx, r: io.TeeReader(io.LimitReader(f, size+1), h)}
	counter := &extentCountingReader{r: reader}
	if err = consume(counter); err != nil {
		return err
	}
	if counter.err != nil {
		return counter.err
	}
	if _, err = io.Copy(io.Discard, counter); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if counter.count != size {
		return fmt.Errorf("member extent changed")
	}
	var final unix.Stat_t
	if err = unix.Fstat(int(f.Fd()), &final); err != nil {
		return err
	}
	if final.Size != size {
		return fmt.Errorf("member extent changed")
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != expected {
		return fmt.Errorf("member digest mismatch")
	}
	return ctx.Err()
}

type extentCountingReader struct {
	r     io.Reader
	count int64
	err   error
}

func (r *extentCountingReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.count += int64(n)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}
