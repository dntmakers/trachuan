package ocr

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type managedLock struct {
	file, dir *os.File
	path      string
	created   bool
	started   bool
	binding   []byte
}

func (m *managedLock) Close() error { return errors.Join(m.file.Close(), m.dir.Close()) }
func openPrivateAt(dir *os.File, name string) (*os.File, error) {
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		return nil, fmt.Errorf("invalid OCR member path: %w", releaseverify.ErrUnsafePath)
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) {
			return nil, fmt.Errorf("OCR state link: %w", releaseverify.ErrUnsafePath)
		}
		if errors.Is(err, unix.ENOENT) {
			return nil, fmt.Errorf("OCR state absent: %w", err)
		}
		return nil, fmt.Errorf("OCR state I/O: %w: %w", releaseverify.ErrPrivateIO, err)
	}
	file := os.NewFile(uintptr(fd), "OCR state")
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("inspect OCR state: %w: %w", releaseverify.ErrPrivateIO, err)
	}
	if err = releaseverify.ValidatePrivateFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("validate OCR state: %w", err)
	}
	if st.Nlink != 1 {
		_ = file.Close()
		return nil, fmt.Errorf("invalid OCR state: %w", releaseverify.ErrUnsafePath)
	}
	return file, nil
}

func readPrivateAt(dir *os.File, name string, limit int64) ([]byte, error) {
	return readPrivateAtAllowEmpty(dir, name, limit, false)
}

func readPrivateAtAllowEmpty(dir *os.File, name string, limit int64, allowEmpty bool) ([]byte, error) {
	file, err := openPrivateAt(dir, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read OCR state: %w: %w", releaseverify.ErrPrivateIO, err)
	}
	if (!allowEmpty && len(data) == 0) || int64(len(data)) > limit {
		return nil, errors.New("invalid OCR state")
	}
	return data, nil
}

func (m *managedLock) verify() error {
	current, err := releaseverify.OpenPrivateDirectory(m.path)
	if err != nil {
		return errors.New("invalid OCR managed directory")
	}
	defer func() { _ = current.Close() }()
	a, e1 := m.dir.Stat()
	b, e2 := current.Stat()
	if e1 != nil || e2 != nil || !os.SameFile(a, b) {
		return errors.New("OCR managed directory changed")
	}
	fd, err := unix.Openat(int(m.dir.Fd()), "lock", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return errors.New("OCR lock changed")
	}
	file := os.NewFile(uintptr(fd), "OCR lock")
	defer func() { _ = file.Close() }()
	if err := releaseverify.ValidatePrivateFile(file); err != nil {
		return err
	}
	a, e1 = m.file.Stat()
	b, e2 = file.Stat()
	var st unix.Stat_t
	if e1 != nil || e2 != nil || !os.SameFile(a, b) || unix.Fstat(fd, &st) != nil || st.Nlink != 1 {
		return errors.New("OCR lock changed")
	}
	if m.binding != nil {
		data, readErr := readPrivateAt(m.dir, "lock", 65536)
		if readErr != nil || !bytes.Equal(data, m.binding) {
			return errors.New("OCR lock binding changed")
		}
	}
	return nil
}

func readOCRPrivateFile(path string, limit int64) ([]byte, error) {
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	return readPrivateAt(dir, filepath.Base(path), limit)
}
