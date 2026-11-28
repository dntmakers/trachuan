package pgrestore

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"golang.org/x/sys/unix"
)

func openDump(source string, size int64) (*os.File, error) {
	fd, err := unix.Open(source, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open dump: %w", err)
	}
	file := os.NewFile(uintptr(fd), source)
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		_ = file.Close()
		return nil, fmt.Errorf("dump size or type mismatch")
	}
	if err = unix.SetNonblock(fd, false); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("clear dump nonblocking flag: %w", err)
	}
	return file, nil
}

func Verify(path, digest string, size int64) error {
	if size < 0 || size == int64(^uint64(0)>>1) || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(digest) {
		return fmt.Errorf("invalid dump identity")
	}
	file, err := openDump(path, size)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	count, err := io.Copy(hash, io.LimitReader(file, size+1))
	if err != nil {
		return fmt.Errorf("hash dump: %w", err)
	}
	if count != size || fmt.Sprintf("%x", hash.Sum(nil)) != digest {
		return fmt.Errorf("dump digest or size mismatch")
	}
	return nil
}

func CopyVerified(source, digest string, size int64) (string, func(), error) {
	if size < 0 || size == int64(^uint64(0)>>1) || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(digest) {
		return "", nil, fmt.Errorf("invalid dump identity")
	}
	in, err := openDump(source, size)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = in.Close() }()
	dir, err := os.MkdirTemp("", "lawreview-dump-")
	if err != nil {
		return "", nil, fmt.Errorf("create private dump directory: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	path := filepath.Join(dir, "dump")
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("create private dump: %w", err)
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(out, h), io.LimitReader(in, size+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || n != size || fmt.Sprintf("%x", h.Sum(nil)) != digest {
		cleanup()
		return "", nil, fmt.Errorf("dump digest or size mismatch")
	}
	return path, cleanup, nil
}
