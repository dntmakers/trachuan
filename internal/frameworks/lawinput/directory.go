package lawinput

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

var errInvalidTempDir = errors.New("invalid restore temporary directory")
var ErrUnsafePath = errors.New("unsafe law input path")

type unsafePathError struct{ cause error }

func (e *unsafePathError) Error() string        { return e.cause.Error() }
func (e *unsafePathError) Unwrap() error        { return e.cause }
func (e *unsafePathError) Is(target error) bool { return target == ErrUnsafePath }

func unsafePath(err error) error { return &unsafePathError{cause: err} }

func openInputDirectory(path string) (*os.File, error) {
	if !validInputDirPath(path) {
		return nil, unsafePath(errors.New("law input directory must be a clean absolute path"))
	}
	var ancestorSticky bool
	fd, err := releaseverify.WalkDirectory(path, func(stage string, fd int, openErr error) error {
		switch stage {
		case "root":
			return fmt.Errorf("open law input root: %w", openErr)
		case "ancestor":
			var checkErr error
			ancestorSticky, checkErr = releaseverify.CheckDirectoryAncestor(fd)
			if checkErr != nil {
				return unsafePath(fmt.Errorf("unsafe law input ancestor: %w", checkErr))
			}
		case "child":
			if openErr != nil {
				wrapped := fmt.Errorf("open law input directory: %w", openErr)
				if errors.Is(openErr, unix.ELOOP) || errors.Is(openErr, unix.ENOTDIR) {
					return unsafePath(wrapped)
				}
				return wrapped
			}
			if ancestorSticky {
				var st unix.Stat_t
				if statErr := unix.Fstat(fd, &st); statErr != nil || st.Uid != uint32(os.Getuid()) {
					return unsafePath(errors.New("unsafe sticky directory child in law input path"))
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sticky, checkErr := releaseverify.CheckDirectoryAncestor(fd)
	if checkErr != nil {
		_ = unix.Close(fd)
		return nil, unsafePath(fmt.Errorf("unsafe law input directory: %w", checkErr))
	}
	if sticky {
		_ = unix.Close(fd)
		return nil, unsafePath(errors.New("law input directory must not be sticky or world-writable"))
	}
	return os.NewFile(uintptr(fd), "law input directory"), nil
}

func checkNoSymlinkDirectory(path string) error {
	if !validInputDirPath(path) {
		return unsafePath(fmt.Errorf("%w: must be a clean absolute path", errInvalidTempDir))
	}
	fd, err := releaseverify.WalkDirectory(path, func(stage string, _ int, openErr error) error {
		if openErr == nil {
			return nil
		}
		if stage == "root" {
			return fmt.Errorf("%w: open root: %w", errInvalidTempDir, openErr)
		}
		wrapped := fmt.Errorf("%w: %w", errInvalidTempDir, openErr)
		if errors.Is(openErr, unix.ELOOP) || errors.Is(openErr, unix.ENOTDIR) {
			return unsafePath(wrapped)
		}
		return wrapped
	})
	if err != nil {
		return err
	}
	if err = unix.Close(fd); err != nil {
		return fmt.Errorf("%w: %w", errInvalidTempDir, err)
	}
	return nil
}

func checkInputEntries(dirFD int) error {
	copyFD, err := unix.Openat(dirFD, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("inspect law input directory: %w", err)
	}
	dir := os.NewFile(uintptr(copyFD), "law input entries")
	names, readErr := dir.Readdirnames(-1)
	closeErr := dir.Close()
	if readErr != nil || closeErr != nil {
		return errors.New("cannot read law input directory entries")
	}
	expected := map[string]bool{
		"manifest.json":          true,
		"manifest.sigstore.json": true,
		"corpus.dump":            true,
	}
	if len(names) != len(expected) {
		return errors.New("law input directory must contain exactly manifest.json, manifest.sigstore.json and corpus.dump")
	}
	seen := make(map[string]bool, len(expected))
	for _, name := range names {
		if !expected[name] || seen[name] {
			return errors.New("unexpected entry in law input directory")
		}
		seen[name] = true
	}
	return nil
}

func openRegularAt(dirFD int, name string) (*os.File, unix.Stat_t, error) {
	fd, err := unix.Openat(dirFD, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		wrapped := fmt.Errorf("open %s: %w", name, err)
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) {
			return nil, unix.Stat_t{}, unsafePath(wrapped)
		}
		return nil, unix.Stat_t{}, wrapped
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Getuid()) {
		_ = unix.Close(fd)
		return nil, unix.Stat_t{}, unsafePath(fmt.Errorf("%s must be a regular file owned by current user", name))
	}
	if err = unix.SetNonblock(fd, false); err != nil {
		_ = unix.Close(fd)
		return nil, unix.Stat_t{}, fmt.Errorf("configure %s: %w", name, err)
	}
	return os.NewFile(uintptr(fd), name), st, nil
}

func readRegularAt(dirFD int, name string, limit int64) ([]byte, error) {
	f, st, err := openRegularAt(dirFD, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if st.Size <= 0 || st.Size > limit {
		return nil, fmt.Errorf("invalid %s size", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) == 0 || int64(len(data)) > limit {
		return nil, fmt.Errorf("invalid %s size", name)
	}
	return data, nil
}

func verifyOpenDump(f *os.File, digest string, size int64) error {
	if size <= 0 || size > MaxDumpBytes || !hexSHA256Pattern.MatchString(digest) {
		return errors.New("invalid verified dump identity")
	}
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Size != size {
		return errors.New("law dump size or type mismatch")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek law dump: %w", err)
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, size+1))
	if err != nil {
		return fmt.Errorf("hash law dump: %w", err)
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != digest {
		return errors.New("law dump size or hash mismatch")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind law dump: %w", err)
	}
	return nil
}
