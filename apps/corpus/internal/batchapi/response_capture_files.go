package batchapi

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

const (
	maxCaptureBytes     = 64 << 20
	maxCaptureRequests  = 100_000
	captureRequestBytes = len(`{"custom_id":""`) + 64 + len(`,"request_hash":""},`) + 64
	captureFieldReserve = 4 << 10
	captureReserve      = int64(maxCaptureRequests*captureRequestBytes + captureFieldReserve)
)

var ErrCaptureTooLarge = errors.New("response capture is too large")

func captureBodyLimit(envelopeLimit int64) int64 { return (envelopeLimit - captureReserve) / 4 * 3 }

func readBounded(r io.Reader, limit int64) ([]byte, bool, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return nil, true, err
	}
	return data, false, err
}

func publishOnce(root, dir, name string, data []byte, sync func(*os.File) error) (result error) {
	parent, err := openCaptureDirectory(root, dir, sync)
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	temp := ".capture-" + strings.TrimSuffix(name, ".json")
	f, err := openAt(parent, temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("create temporary capture: %w", err)
	}
	defer func() {
		removeErr := ignoringEINTR(func() error { return unix.Unlinkat(int(parent.Fd()), temp, 0) })
		if removeErr != nil && !errors.Is(removeErr, unix.ENOENT) {
			result = errors.Join(result, fmt.Errorf("remove temporary capture: %w", removeErr))
		}
	}()
	_, err = f.Write(data)
	if err == nil {
		err = sync(f)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("write temporary capture: %w", err)
	}
	err = ignoringEINTR(func() error { return unix.Linkat(int(parent.Fd()), temp, int(parent.Fd()), name, 0) })
	if errors.Is(err, unix.EEXIST) {
		existing, readErr := readCaptureFile(root, filepath.Join(dir, name), maxCaptureBytes)
		if readErr != nil {
			return readErr
		}
		if !bytes.Equal(existing, data) {
			return fmt.Errorf("capture identity already holds different bytes")
		}
	} else if err != nil {
		return fmt.Errorf("install capture: %w", err)
	}
	if err = ignoringEINTR(func() error { return unix.Unlinkat(int(parent.Fd()), temp, 0) }); err != nil {
		return fmt.Errorf("remove temporary capture: %w", err)
	}
	if err = sync(parent); err != nil {
		return fmt.Errorf("sync capture directory: %w", err)
	}
	return nil
}

func readCaptureFile(root, rel string, limit int64) ([]byte, error) {
	dir, name := filepath.Split(rel)
	if !plainName(name) {
		return nil, fmt.Errorf("invalid response capture path")
	}
	parent, err := openCaptureDirectory(root, filepath.Clean(dir), nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = parent.Close() }()
	f, err := openAt(parent, name, unix.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open response capture: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err = privateNode(f, unix.S_IFREG); err != nil {
		return nil, err
	}
	data, overflow, err := readBounded(f, limit)
	if overflow {
		return nil, fmt.Errorf("%w: file exceeds %d bytes", ErrCaptureTooLarge, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("read response capture: %w", err)
	}
	return data, nil
}

func openCaptureDirectory(root, dir string, createSync func(*os.File) error) (*os.File, error) {
	parent, err := os.Open(root)
	if err != nil {
		return nil, fmt.Errorf("open capture root: %w", err)
	}
	if info, statErr := parent.Stat(); statErr != nil || !info.IsDir() {
		_ = parent.Close()
		return nil, fmt.Errorf("capture root is not a directory")
	}
	if dir == "." {
		return parent, nil
	}
	for _, part := range strings.Split(dir, string(filepath.Separator)) {
		next, enterErr := enterCaptureDirectory(parent, part, createSync)
		_ = parent.Close()
		if enterErr != nil {
			return nil, enterErr
		}
		parent = next
	}
	return parent, nil
}

func enterCaptureDirectory(parent *os.File, part string, createSync func(*os.File) error) (*os.File, error) {
	if !plainName(part) {
		return nil, fmt.Errorf("invalid response capture path")
	}
	if createSync != nil {
		err := ignoringEINTR(func() error { return unix.Mkdirat(int(parent.Fd()), part, 0700) })
		if err == nil {
			err = createSync(parent)
		} else if errors.Is(err, unix.EEXIST) {
			err = nil
		}
		if err != nil {
			return nil, fmt.Errorf("create capture directory: %w", err)
		}
	}
	next, err := openAt(parent, part, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, fmt.Errorf("open capture directory: %w", err)
	}
	if err = privateNode(next, unix.S_IFDIR); err != nil {
		_ = next.Close()
		return nil, err
	}
	return next, nil
}

func openAt(parent *os.File, name string, flags int, mode uint32) (*os.File, error) {
	fd := -1
	err := ignoringEINTR(func() error {
		var openErr error
		fd, openErr = unix.Openat(int(parent.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, mode)
		return openErr
	})
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

func privateNode(f *os.File, kind uint32) error {
	var st unix.Stat_t
	if err := ignoringEINTR(func() error { return unix.Fstat(int(f.Fd()), &st) }); err != nil {
		return err
	}
	if uint32(st.Mode)&unix.S_IFMT != kind || int(st.Uid) != os.Geteuid() || st.Mode&0077 != 0 {
		return fmt.Errorf("response capture path is not private")
	}
	return nil
}

func ignoringEINTR(call func() error) error {
	for {
		if err := call(); !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

func plainName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsRune(name, filepath.Separator)
}
