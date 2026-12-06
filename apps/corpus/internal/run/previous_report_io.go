package run

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"golang.org/x/sys/unix"
)

const predecessorDiskReserve uint64 = 2 << 30

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *ctxReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(p)
	if n > 0 {
		if ctxErr := r.ctx.Err(); ctxErr != nil {
			return n, ctxErr
		}
	}
	return n, err
}

type ctxWriter struct {
	ctx context.Context
	w   io.Writer
}

func (w *ctxWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := w.w.Write(p)
	if err != nil {
		return n, err
	}
	if ctxErr := w.ctx.Err(); ctxErr != nil {
		return n, ctxErr
	}
	return n, nil
}

func splitRawNoFollowFilePath(raw string) (string, string, error) {
	if raw == "" || strings.ContainsRune(raw, 0) || strings.HasSuffix(raw, "/") {
		return "", "", fmt.Errorf("invalid file path %q", raw)
	}
	for _, part := range strings.Split(raw, "/") {
		if part == ".." {
			return "", "", errors.New("parent component in path")
		}
	}
	idx := strings.LastIndexByte(raw, '/')
	var dirRaw, base string
	switch idx {
	case -1:
		dirRaw, base = ".", raw
	case 0:
		dirRaw, base = "/", raw[1:]
	default:
		dirRaw, base = raw[:idx], raw[idx+1:]
	}
	if base == "" || base == "." || base == ".." {
		return "", "", fmt.Errorf("invalid file path %q", raw)
	}
	return dirRaw, base, nil
}

func openDirNoFollow(ctx context.Context, path string) (int, error) {
	if path == "" || strings.ContainsRune(path, 0) {
		return -1, errors.New("empty or invalid directory path")
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if part == ".." {
			return -1, errors.New("parent component in path")
		}
	}
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	root := "."
	if strings.HasPrefix(path, "/") {
		root = "/"
	}
	flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Open(root, flags, 0)
	if err != nil {
		return -1, err
	}
	for _, part := range parts {
		if part == "" || part == "." {
			continue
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

func readFileNoFollowBounded(ctx context.Context, path string, limit int64) ([]byte, error) {
	dirRaw, base, err := splitRawNoFollowFilePath(path)
	if err != nil {
		return nil, err
	}
	dirfd, err := openDirNoFollow(ctx, dirRaw)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(dirfd) }()
	return readMemberNoFollowBounded(ctx, dirfd, base, limit)
}

func readMemberNoFollowBounded(ctx context.Context, dirfd int, name string, limit int64) ([]byte, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return nil, fmt.Errorf("invalid member name %q", name)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fd, err := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer func() { _ = f.Close() }()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	return readBoundedReader(ctx, f, name, limit)
}

func readBoundedReader(ctx context.Context, src io.Reader, name string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(&ctxReader{ctx: ctx, r: src}, limit+1))
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds %d byte limit", name, limit)
	}
	return data, nil
}

func stageIdentityNoFollow(ctx context.Context, dirfd int, stageRoot string, checkDisk func(string, uint64) error, otherBytes uint64) (string, string, releasechange.ValidatedIdentity, error) {
	if err := ctx.Err(); err != nil {
		return "", "", releasechange.ValidatedIdentity{}, err
	}
	fd, err := unix.Openat(dirfd, releasechange.PredecessorIdentityFile, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", "", releasechange.ValidatedIdentity{}, fmt.Errorf("open predecessor identity: %w", err)
	}
	src := os.NewFile(uintptr(fd), releasechange.PredecessorIdentityFile)
	defer func() { _ = src.Close() }()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return "", "", releasechange.ValidatedIdentity{}, fmt.Errorf("stat predecessor identity: %w", err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG {
		return "", "", releasechange.ValidatedIdentity{}, errors.New("predecessor identity is not a regular file")
	}
	if stat.Size < 0 || stat.Size > releasechange.IdentitySizeLimit {
		return "", "", releasechange.ValidatedIdentity{}, errors.New("predecessor identity exceeds size limit")
	}
	if err = checkDisk(stageRoot, otherBytes+2*uint64(stat.Size)); err != nil {
		return "", "", releasechange.ValidatedIdentity{}, err
	}
	return stageIdentityReader(ctx, src, stageRoot)
}

func stageIdentityReader(ctx context.Context, src io.Reader, stageRoot string) (string, string, releasechange.ValidatedIdentity, error) {
	if err := ctx.Err(); err != nil {
		return "", "", releasechange.ValidatedIdentity{}, err
	}
	stageDir, err := os.MkdirTemp(stageRoot, "predecessor-identity-")
	if err != nil {
		return "", "", releasechange.ValidatedIdentity{}, fmt.Errorf("create identity staging dir: %w", err)
	}
	stagedPath := filepath.Join(stageDir, releasechange.PredecessorIdentityFile)
	outFile, err := os.OpenFile(stagedPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		_ = os.RemoveAll(stageDir)
		return "", "", releasechange.ValidatedIdentity{}, fmt.Errorf("create staged identity: %w", err)
	}
	cleanup := func() {
		_ = outFile.Close()
		_ = os.RemoveAll(stageDir)
	}
	bw := bufio.NewWriterSize(outFile, 1<<16)
	limited := io.LimitReader(&ctxReader{ctx: ctx, r: src}, releasechange.IdentitySizeLimit+1)
	tee := io.TeeReader(limited, &ctxWriter{ctx: ctx, w: bw})
	validated, err := releasechange.ValidateIdentityStream(tee)
	if err != nil {
		cleanup()
		return "", "", releasechange.ValidatedIdentity{}, err
	}
	if err = ctx.Err(); err != nil {
		cleanup()
		return "", "", releasechange.ValidatedIdentity{}, err
	}
	var probe [1]byte
	if n, readErr := tee.Read(probe[:]); readErr != nil && !errors.Is(readErr, io.EOF) {
		cleanup()
		return "", "", releasechange.ValidatedIdentity{}, fmt.Errorf("finish reading predecessor identity: %w", readErr)
	} else if n != 0 || validated.Bytes() > releasechange.IdentitySizeLimit {
		cleanup()
		return "", "", releasechange.ValidatedIdentity{}, errors.New("predecessor identity exceeds size limit")
	}
	if err = ctx.Err(); err != nil {
		cleanup()
		return "", "", releasechange.ValidatedIdentity{}, err
	}
	if err = bw.Flush(); err != nil {
		cleanup()
		return "", "", releasechange.ValidatedIdentity{}, fmt.Errorf("flush staged identity: %w", err)
	}
	if err = ctx.Err(); err != nil {
		cleanup()
		return "", "", releasechange.ValidatedIdentity{}, err
	}
	if err = outFile.Sync(); err != nil {
		cleanup()
		return "", "", releasechange.ValidatedIdentity{}, fmt.Errorf("sync staged identity: %w", err)
	}
	if err = outFile.Close(); err != nil {
		_ = os.RemoveAll(stageDir)
		return "", "", releasechange.ValidatedIdentity{}, fmt.Errorf("close staged identity: %w", err)
	}
	if err = ctx.Err(); err != nil {
		_ = os.RemoveAll(stageDir)
		return "", "", releasechange.ValidatedIdentity{}, err
	}
	return stageDir, stagedPath, validated, nil
}

func copyVerifiedStagedFile(ctx context.Context, srcPath, dstPath, expectedSHA256 string, limit int64) error {
	dirRaw, base, err := splitRawNoFollowFilePath(srcPath)
	if err != nil {
		return err
	}
	dirfd, err := openDirNoFollow(ctx, dirRaw)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(dirfd) }()
	fd, err := unix.Openat(dirfd, base, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	src := os.NewFile(uintptr(fd), base)
	defer func() { _ = src.Close() }()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG {
		return errors.New("staged identity is not a regular file")
	}
	return copyVerifiedReader(ctx, src, dstPath, expectedSHA256, limit)
}

func copyVerifiedReader(ctx context.Context, src io.Reader, dstPath, expectedSHA256 string, limit int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	cleanup := func() {
		_ = dst.Close()
		_ = os.Remove(dstPath)
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(&ctxWriter{ctx: ctx, w: dst}, h), io.LimitReader(&ctxReader{ctx: ctx, r: src}, limit+1))
	if copyErr != nil {
		cleanup()
		return copyErr
	}
	if err = ctx.Err(); err != nil {
		cleanup()
		return err
	}
	if err = dst.Close(); err != nil {
		_ = os.Remove(dstPath)
		return err
	}
	if n > limit {
		_ = os.Remove(dstPath)
		return errors.New("staged identity exceeds size limit")
	}
	if hex.EncodeToString(h.Sum(nil)) != expectedSHA256 {
		_ = os.Remove(dstPath)
		return errors.New("staged identity digest changed before publish")
	}
	if err = ctx.Err(); err != nil {
		_ = os.Remove(dstPath)
		return err
	}
	return nil
}

func checkCapsuleDiskSpace(path string, needed uint64) error {
	if path == "" {
		return errors.New("missing artifact path")
	}
	minimum := needed + predecessorDiskReserve
	if minimum < needed {
		return errors.New("predecessor disk requirement overflow")
	}
	clean := filepath.Clean(path)
	for {
		var stats syscall.Statfs_t
		err := syscall.Statfs(clean, &stats)
		if err == nil {
			bsize := uint64(stats.Bsize)
			if bsize == 0 || uint64(stats.Bavail) < minimum/bsize || uint64(stats.Bavail)*bsize < minimum {
				return errors.New("insufficient free disk for predecessor capsule")
			}
			return nil
		}
		if !errors.Is(err, syscall.ENOENT) {
			return fmt.Errorf("check free disk: %w", err)
		}
		parent := filepath.Dir(clean)
		if parent == clean {
			return errors.New("artifact disk path does not exist")
		}
		clean = parent
	}
}
