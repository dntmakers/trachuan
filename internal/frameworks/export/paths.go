package export

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type dirIdentity struct {
	dev uint64
	ino uint64
}

func isCleanAbsPath(path string) bool {
	return path != "" && filepath.IsAbs(path) && filepath.Clean(path) == path && path != "/"
}

func checkWorkInputPath(path, label string) error {
	if !isCleanAbsPath(path) {
		return fmt.Errorf("%s must be a clean absolute path", label)
	}
	checked, err := build.CheckedDirectory(path)
	if err != nil {
		if strings.Contains(err.Error(), "sync folder refused") {
			return fmt.Errorf("%s sync folder refused", label)
		}
		return fmt.Errorf("%s safety check failed", label)
	}
	if checked != path {
		return fmt.Errorf("%s must not contain symlinks", label)
	}
	return nil
}

func openSafeDirectory(path string, allowStickyTarget bool) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("path must be absolute and clean")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot open directory")
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		sticky, checkErr := releaseverify.CheckDirectoryAncestor(fd)
		if checkErr != nil {
			_ = unix.Close(fd)
			return nil, errors.New("unsafe directory ancestor")
		}
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		_ = unix.Close(fd)
		if openErr != nil {
			return nil, errors.New("unsafe directory path")
		}
		if sticky {
			var st unix.Stat_t
			if statErr := unix.Fstat(next, &st); statErr != nil || st.Uid != uint32(os.Getuid()) {
				_ = unix.Close(next)
				return nil, errors.New("unsafe sticky directory child")
			}
		}
		fd = next
	}
	sticky, checkErr := releaseverify.CheckDirectoryAncestor(fd)
	if checkErr != nil {
		_ = unix.Close(fd)
		return nil, errors.New("unsafe directory ancestor")
	}
	if sticky && !allowStickyTarget {
		_ = unix.Close(fd)
		return nil, errors.New("directory must not be sticky or world-writable")
	}
	return os.NewFile(uintptr(fd), "directory"), nil
}

func openChildDirectory(parentFD int, name, label string) (*os.File, error) {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return nil, fmt.Errorf("invalid %s name", label)
	}
	fd, err := unix.Openat(parentFD, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s", label)
	}
	var st unix.Stat_t
	if statErr := unix.Fstat(fd, &st); statErr != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFDIR || st.Uid != uint32(os.Getuid()) {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("unsafe %s", label)
	}
	sticky, checkErr := releaseverify.CheckDirectoryAncestor(fd)
	if checkErr != nil || sticky {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("unsafe %s permissions", label)
	}
	return os.NewFile(uintptr(fd), label), nil
}

func fdIdentity(fd int) (dirIdentity, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return dirIdentity{}, errors.New("cannot inspect directory")
	}
	return dirIdentity{dev: uint64(st.Dev), ino: uint64(st.Ino)}, nil
}

func ancestorIdentities(dirFD int) (map[dirIdentity]bool, error) {
	seen := map[dirIdentity]bool{}
	cur, err := unix.Openat(dirFD, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot inspect directory ancestors")
	}
	defer func() {
		if cur >= 0 {
			_ = unix.Close(cur)
		}
	}()
	for {
		id, statErr := fdIdentity(cur)
		if statErr != nil {
			return nil, errors.New("cannot inspect directory ancestors")
		}
		if seen[id] {
			return seen, nil
		}
		seen[id] = true
		parent, openErr := unix.Openat(cur, "..", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if openErr != nil {
			return nil, errors.New("cannot inspect directory ancestors")
		}
		_ = unix.Close(cur)
		cur = parent
	}
}

func checkOutputTarget(outParent *os.File, targetName string, inputs ...*os.File) error {
	outAncestors, err := ancestorIdentities(int(outParent.Fd()))
	if err != nil {
		return err
	}
	for _, in := range inputs {
		inID, idErr := fdIdentity(int(in.Fd()))
		if idErr != nil {
			return idErr
		}
		if outAncestors[inID] {
			return errors.New("output path overlaps input directory")
		}
	}
	var st unix.Stat_t
	err = unix.Fstatat(int(outParent.Fd()), targetName, &st, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err == nil {
		targetID := dirIdentity{dev: uint64(st.Dev), ino: uint64(st.Ino)}
		for _, in := range inputs {
			inAncestors, ancErr := ancestorIdentities(int(in.Fd()))
			if ancErr != nil {
				return ancErr
			}
			if inAncestors[targetID] {
				return errors.New("output path overlaps input directory")
			}
		}
	}
	return errors.New("output already exists or cannot be checked")
}

func directoryNames(fd int) ([]string, error) {
	copyFD, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot inspect directory")
	}
	dir := os.NewFile(uintptr(copyFD), "directory entries")
	names, readErr := dir.Readdirnames(-1)
	closeErr := dir.Close()
	if readErr != nil || closeErr != nil {
		return nil, errors.New("cannot inspect directory")
	}
	return names, nil
}

func checkExactEntries(dirFD int, expected []string, label string) error {
	names, err := directoryNames(dirFD)
	if err != nil {
		return fmt.Errorf("cannot inspect %s", label)
	}
	want := make(map[string]bool, len(expected))
	for _, name := range expected {
		want[name] = true
	}
	if len(names) < len(want) {
		return fmt.Errorf("missing entry in %s", label)
	}
	if len(names) > len(want) {
		return fmt.Errorf("extra entry in %s", label)
	}
	seen := make(map[string]bool, len(want))
	for _, name := range names {
		if !want[name] || seen[name] {
			return fmt.Errorf("unexpected entry in %s", label)
		}
		seen[name] = true
	}
	return nil
}

func readRegularAt(dirFD int, name string, limit int64) ([]byte, error) {
	fd, err := unix.Openat(dirFD, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s failed", name)
	}
	var st unix.Stat_t
	if statErr := unix.Fstat(fd, &st); statErr != nil || uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Getuid()) {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("%s must be a regular file owned by current user", name)
	}
	if nbErr := unix.SetNonblock(fd, false); nbErr != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("open %s failed", name)
	}
	f := os.NewFile(uintptr(fd), name)
	defer func() { _ = f.Close() }()
	if st.Size <= 0 || st.Size > limit {
		return nil, fmt.Errorf("invalid %s size", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s failed", name)
	}
	if len(data) == 0 || int64(len(data)) > limit {
		return nil, fmt.Errorf("invalid %s size", name)
	}
	return data, nil
}
