package releaseverify

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

type managed struct {
	dir, cache      *os.File
	path, cachePath string
}

func (m *managed) Close() { _ = m.dir.Close(); _ = m.cache.Close() }
func openManaged(home string, create bool) (*managed, error) {
	if !filepath.IsAbs(home) || filepath.Clean(home) != home {
		return nil, errors.New("invalid account home")
	}
	components := strings.Split(strings.TrimPrefix(home, "/"), "/")
	homeDepth := len(components)
	components = append(components, "Library", "Application Support", "trachuan", "release-verifier")
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot open managed path")
	}
	for i, name := range components {
		sticky, ancestorErr := checkAncestor(fd)
		if ancestorErr != nil {
			_ = unix.Close(fd)
			return nil, ancestorErr
		}
		if checkWorktree(fd) != nil {
			_ = unix.Close(fd)
			return nil, errors.New("managed state is inside worktree")
		}
		next, openErr := unix.Openat(fd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if errors.Is(openErr, unix.ENOENT) && create && i >= homeDepth {
			if makeErr := unix.Mkdirat(fd, name, 0700); makeErr != nil && !errors.Is(makeErr, unix.EEXIST) {
				_ = unix.Close(fd)
				return nil, errors.New("cannot create managed path")
			}
			next, openErr = unix.Openat(fd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		}
		_ = unix.Close(fd)
		if openErr != nil {
			return nil, errors.New("cannot open managed path")
		}
		if sticky {
			var child unix.Stat_t
			if err = unix.Fstat(next, &child); err != nil || checkStickyChild(sticky, child.Uid, uint32(os.Getuid())) != nil {
				_ = unix.Close(next)
				return nil, errors.New("unsafe sticky ancestor child")
			}
		}
		fd = next
	}
	dir := os.NewFile(uintptr(fd), "managed directory")
	if err = checkWorktree(fd); err != nil {
		_ = dir.Close()
		return nil, err
	}
	if checkErr := checkOwned(fd, unix.S_IFDIR, 0700, true); checkErr != nil {
		_ = dir.Close()
		return nil, checkErr
	}
	cacheFD, err := unix.Openat(fd, "tuf", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if errors.Is(err, unix.ENOENT) && create {
		if makeErr := unix.Mkdirat(fd, "tuf", 0700); makeErr != nil && !errors.Is(makeErr, unix.EEXIST) {
			_ = dir.Close()
			return nil, errors.New("cannot create trust cache")
		}
		cacheFD, err = unix.Openat(fd, "tuf", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	}
	if err != nil {
		_ = dir.Close()
		return nil, errors.New("cannot open trust cache")
	}
	cache := os.NewFile(uintptr(cacheFD), "trust cache")
	m := &managed{dir: dir, cache: cache, path: filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier"), cachePath: filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier", "tuf")}
	if err = checkWorktree(cacheFD); err == nil {
		err = checkOwned(cacheFD, unix.S_IFDIR, 0700, true)
	}
	if err == nil {
		err = checkCache(cacheFD, 0)
	}
	if err == nil {
		_, err = m.root(true)
	}
	if err != nil {
		m.Close()
		return nil, err
	}
	return m, nil
}
func checkStickyChild(sticky bool, owner, current uint32) error {
	if sticky && owner != current {
		return errors.New("unsafe sticky ancestor child")
	}
	return nil
}

func ancestorMode(owner, mode, current uint32) (bool, error) {
	if owner != 0 && owner != current {
		return false, errors.New("unsafe ancestor owner")
	}
	if mode&01000 != 0 && owner != 0 {
		return false, errors.New("unsafe ancestor sticky bit")
	}
	if mode&0022 != 0 {
		if owner != 0 || mode&01000 == 0 {
			return false, errors.New("unsafe ancestor permissions")
		}
		return true, nil
	}
	return false, nil
}

func checkAncestor(fd int) (bool, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return false, fmt.Errorf("inspect ancestor: %w", err)
	}
	if uint32(st.Mode)&unix.S_IFMT != unix.S_IFDIR {
		return false, errors.New("invalid ancestor")
	}
	sticky, err := ancestorMode(st.Uid, uint32(st.Mode), uint32(os.Getuid()))
	if err != nil {
		return false, err
	}
	if err = denyOnlyACL(fd); err != nil {
		return false, fmt.Errorf("unsafe ancestor ACL: %w", err)
	}
	return sticky, nil
}

func checkWorktree(fd int) error {
	var st unix.Stat_t
	if err := unix.Fstatat(fd, ".git", &st, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		return errors.New("managed state is inside worktree")
	} else if !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("inspect worktree: %w", err)
	}
	return nil
}

func checkOwned(fd int, kind uint32, mode uint32, acl bool) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fmt.Errorf("inspect managed state: %w", err)
	}
	if st.Uid != uint32(os.Getuid()) || uint32(st.Mode)&unix.S_IFMT != kind || uint32(st.Mode)&07777 != mode {
		return errors.New("unsafe managed state")
	}
	if acl {
		if err := noACL(fd); err != nil {
			return fmt.Errorf("unsafe managed state: %w", err)
		}
	}
	return nil
}
func checkCache(fd, depth int) error {
	if depth > 128 {
		return errors.New("trust cache nesting limit")
	}
	if err := checkWorktree(fd); err != nil {
		return err
	}
	copyFD, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return errors.New("cannot inspect trust cache")
	}
	dir := os.NewFile(uintptr(copyFD), "trust cache")
	defer func() { _ = dir.Close() }()
	entries, err := dir.Readdirnames(-1)
	if err != nil {
		return errors.New("cannot inspect trust cache")
	}
	for _, name := range entries {
		child, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			return errors.New("unsafe trust cache entry")
		}
		var st unix.Stat_t
		err = unix.Fstat(child, &st)
		if err != nil || st.Uid != uint32(os.Getuid()) || st.Mode&0022 != 0 || (st.Mode&unix.S_IFMT != unix.S_IFREG && st.Mode&unix.S_IFMT != unix.S_IFDIR) {
			_ = unix.Close(child)
			return errors.New("unsafe trust cache entry")
		}
		if st.Mode&unix.S_IFMT == unix.S_IFDIR {
			err = checkCache(child, depth+1)
		}
		_ = unix.Close(child)
		if err != nil {
			return err
		}
	}
	return nil
}
func (m *managed) root(optional bool) ([]byte, error) {
	fd, err := unix.Openat(int(m.dir.Fd()), "trusted_root.json", unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if errors.Is(err, unix.ENOENT) && optional {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("cannot open managed trust root")
	}
	f := os.NewFile(uintptr(fd), "trust root")
	defer func() { _ = f.Close() }()
	if checkErr := checkOwned(fd, unix.S_IFREG, 0600, true); checkErr != nil {
		return nil, checkErr
	}
	b, err := io.ReadAll(io.LimitReader(f, 2*1024*1024+1))
	if err != nil || len(b) == 0 || len(b) > 2*1024*1024 {
		return nil, errors.New("invalid managed trust root")
	}
	return b, nil
}
