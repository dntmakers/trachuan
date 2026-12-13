package sgcache

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

const MaxBytes = 20_000_000

type Ref struct {
	SHA256 string
	Size   int64
}

func validRef(ref Ref) bool {
	if ref.Size < 0 || ref.Size > MaxBytes || len(ref.SHA256) != 64 {
		return false
	}
	for _, c := range ref.SHA256 {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func readObject(ctx context.Context, dir int, name string, ref Ref) ([]byte, error) {
	fd, err := unix.Openat(dir, name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open object: %w", err)
	}
	f := os.NewFile(uintptr(fd), "object")
	defer func() { _ = f.Close() }()
	var st unix.Stat_t
	if statErr := unix.Fstat(fd, &st); statErr != nil {
		return nil, fmt.Errorf("stat object: %w", statErr)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || uint32(st.Mode)&07777 != 0600 || st.Uid != uint32(os.Getuid()) || st.Nlink != 1 {
		return nil, fmt.Errorf("unsafe object")
	}
	if aclErr := checkACL(fd, false); aclErr != nil {
		return nil, fmt.Errorf("object permissions: %w", aclErr)
	}
	if st.Size != ref.Size {
		return nil, fmt.Errorf("object size: %w", ErrCorrupt)
	}
	data := make([]byte, ref.Size)
	for pos := 0; pos < len(data); {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		n, e := f.Read(data[pos:])
		pos += n
		if e != nil {
			if errors.Is(e, io.EOF) {
				return nil, fmt.Errorf("short object: %w", ErrCorrupt)
			}
			return nil, fmt.Errorf("read object: %w", e)
		}
		if n == 0 {
			return nil, fmt.Errorf("short object: %w", ErrCorrupt)
		}
	}
	var extra [1]byte
	n, err := f.Read(extra[:])
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("read object: %w", err)
	}
	if n != 0 {
		return nil, fmt.Errorf("long object: %w", ErrCorrupt)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != ref.SHA256 {
		return nil, fmt.Errorf("object digest: %w", ErrCorrupt)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Store) Read(ctx context.Context, ref Ref) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validRef(ref) {
		return nil, fmt.Errorf("invalid reference: %w", ErrCorrupt)
	}
	dir, err := s.directory()
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(dir) }()
	return readObject(ctx, dir, ref.SHA256, ref)
}

func (s *Store) Put(ctx context.Context, body []byte) (Ref, error) {
	return s.put(ctx, body, install)
}

func (s *Store) put(ctx context.Context, body []byte, installFn func(int, string, string) error) (result Ref, resultErr error) {
	if err := ctx.Err(); err != nil {
		return Ref{}, err
	}
	if len(body) > MaxBytes {
		return Ref{}, fmt.Errorf("object too large")
	}
	sum := sha256.Sum256(body)
	ref := Ref{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}
	dir, err := s.directory()
	if err != nil {
		return Ref{}, err
	}
	defer func() { _ = unix.Close(dir) }()
	if _, err = readObject(ctx, dir, ref.SHA256, ref); err == nil {
		if syncErr := unix.Fsync(dir); syncErr != nil {
			return Ref{}, fmt.Errorf("sync object directory: %w", syncErr)
		}
		return ref, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return Ref{}, err
	}
	var random [16]byte
	if _, randomErr := rand.Read(random[:]); randomErr != nil {
		return Ref{}, fmt.Errorf("temporary name: %w", randomErr)
	}
	temp := ".tmp-" + hex.EncodeToString(random[:])
	fd, err := unix.Openat(dir, temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return Ref{}, fmt.Errorf("create temporary object: %w", err)
	}
	f := os.NewFile(uintptr(fd), "temporary object")
	defer func() {
		if cleanupErr := unix.Unlinkat(dir, temp, 0); cleanupErr != nil && !errors.Is(cleanupErr, unix.ENOENT) {
			result = Ref{}
			resultErr = errors.Join(resultErr, fmt.Errorf("remove temporary object: %w", cleanupErr))
		}
	}()
	for pos := 0; pos < len(body); {
		if err := ctx.Err(); err != nil {
			_ = f.Close()
			return Ref{}, err
		}
		end := min(pos+65536, len(body))
		n, e := f.Write(body[pos:end])
		pos += n
		if e != nil {
			_ = f.Close()
			return Ref{}, fmt.Errorf("write object: %w", e)
		}
		if n == 0 {
			_ = f.Close()
			return Ref{}, io.ErrShortWrite
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return Ref{}, fmt.Errorf("sync object: %w", err)
	}
	if err := f.Close(); err != nil {
		return Ref{}, fmt.Errorf("close object: %w", err)
	}
	if _, err := readObject(ctx, dir, temp, ref); err != nil {
		return Ref{}, fmt.Errorf("verify temporary object: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return Ref{}, err
	}
	if err := installFn(dir, temp, ref.SHA256); err != nil {
		if !errors.Is(err, unix.EEXIST) {
			return Ref{}, fmt.Errorf("install object: %w", err)
		}
	}
	if _, err := readObject(ctx, dir, ref.SHA256, ref); err != nil {
		return Ref{}, err
	}
	if err := unix.Fsync(dir); err != nil {
		return Ref{}, fmt.Errorf("sync object directory: %w", err)
	}
	return ref, nil
}
