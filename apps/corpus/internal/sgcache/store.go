package sgcache

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

var ErrCorrupt = errors.New("corrupt cache object")

type identity struct {
	dev uint64
	ino uint64
}
type Store struct {
	root  string
	parts []string
	ids   []identity
}

func validID(id string) bool {
	if len(id) < 1 || len(id) > 64 || id[0] == '-' || id[len(id)-1] == '-' {
		return false
	}
	for _, c := range id {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

func openDir(parent int, name string) (int, error) {
	fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("open directory %q: %w", name, err)
	}
	return fd, nil
}

func checkDir(fd int) (identity, error) {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return identity{}, fmt.Errorf("stat directory: %w", err)
	}
	if st.Uid != uint32(os.Getuid()) || uint32(st.Mode)&07777 != 0700 {
		return identity{}, fmt.Errorf("unsafe directory")
	}
	if err := checkACL(fd, true); err != nil {
		return identity{}, fmt.Errorf("directory permissions: %w", err)
	}
	return identity{uint64(st.Dev), st.Ino}, nil
}

func rootDir(root string) (int, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("open filesystem root: %w", err)
	}
	for _, part := range strings.Split(strings.TrimPrefix(root, "/"), "/") {
		next, e := openDir(fd, part)
		_ = unix.Close(fd)
		if e != nil {
			return -1, e
		}
		fd = next
	}
	return fd, nil
}

func Open(root, purpose, id string) (*Store, error) {
	return openStore(root, purpose, id, unix.Fsync)
}

func openStore(root, purpose, id string, syncDir func(int) error) (*Store, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || filepath.Base(root) != "sso-v1" {
		return nil, fmt.Errorf("invalid root")
	}
	var parts []string
	switch purpose {
	case "production":
		if id != "" {
			return nil, fmt.Errorf("invalid production id")
		}
		parts = []string{"production", "objects"}
	case "trials", "fixtures":
		if !validID(id) {
			return nil, fmt.Errorf("invalid store id")
		}
		parts = []string{purpose, id, "objects"}
	default:
		return nil, fmt.Errorf("invalid purpose")
	}
	fd, err := rootDir(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(fd) }()
	first, err := checkDir(fd)
	if err != nil {
		return nil, err
	}
	ids := []identity{first}
	for _, part := range parts {
		if err = unix.Mkdirat(fd, part, 0700); err != nil && !errors.Is(err, unix.EEXIST) {
			return nil, fmt.Errorf("create directory: %w", err)
		}
		next, e := openDir(fd, part)
		if e != nil {
			return nil, e
		}
		ident, e := checkDir(next)
		if e != nil {
			_ = unix.Close(next)
			return nil, e
		}
		if e = syncDir(fd); e != nil {
			_ = unix.Close(next)
			return nil, fmt.Errorf("sync parent directory: %w", e)
		}
		_ = unix.Close(fd)
		fd = next
		ids = append(ids, ident)
	}
	return &Store{root: root, parts: parts, ids: ids}, nil
}

func (s *Store) directory() (int, error) {
	fd, err := rootDir(s.root)
	if err != nil {
		return -1, namespaceError(err)
	}
	for i := 0; ; i++ {
		ident, e := checkDir(fd)
		if e != nil {
			_ = unix.Close(fd)
			return -1, e
		}
		if ident != s.ids[i] {
			_ = unix.Close(fd)
			return -1, fmt.Errorf("store namespace changed")
		}
		if i == len(s.parts) {
			return fd, nil
		}
		next, e := openDir(fd, s.parts[i])
		_ = unix.Close(fd)
		if e != nil {
			return -1, namespaceError(e)
		}
		fd = next
	}
}

func namespaceError(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("store namespace missing: %v", err)
	}
	return err
}
