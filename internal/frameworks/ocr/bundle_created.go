package ocr

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type createdStageEntry struct {
	stat unix.Stat_t
	dir  bool
}

type createdStage struct {
	entries map[string]createdStageEntry
}

func (c *createdStage) record(path string, f *os.File, dir bool) error {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return err
	}
	c.entries[path] = createdStageEntry{stat: st, dir: dir}
	return nil
}

func (c *createdStage) matches(n *stageNode, path string) error {
	e, ok := c.entries[path]
	if !ok || e.dir != n.dir || e.stat.Dev != n.stat.Dev || e.stat.Ino != n.stat.Ino {
		return errors.New("created stage entry changed")
	}
	for _, child := range n.children {
		p := child.name
		if path != "" {
			p = path + "/" + p
		}
		if err := c.matches(child, p); err != nil {
			return err
		}
	}
	return nil
}

func (c *createdStage) remove(parent *os.File, parentPath, name string) error {
	return c.removeEntry(parent, parentPath, name, "")
}

func (c *createdStage) removeEntry(parent *os.File, parentPath, name, key string) error {
	e, ok := c.entries[key]
	if !ok {
		return errors.New("unrecorded stage entry")
	}
	var st unix.Stat_t
	if err := unix.Fstatat(int(parent.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if st.Dev != e.stat.Dev || st.Ino != e.stat.Ino {
		return errors.New("created stage entry changed")
	}
	if e.dir {
		prefix := key
		if prefix != "" {
			prefix += "/"
		}
		hasChildren := false
		for child := range c.entries {
			if child != key && strings.HasPrefix(child, prefix) {
				hasChildren = true
				break
			}
		}
		if !hasChildren {
			return removeEmptyCreatedDirectory(parent, name, e.stat)
		}
		path := filepath.Join(parentPath, name)
		f, err := releaseverify.OpenPrivateDirectory(path)
		if err != nil {
			return errors.New("inaccessible nonempty created stage directory")
		}
		defer func() { _ = f.Close() }()
		var opened unix.Stat_t
		if err = unix.Fstat(int(f.Fd()), &opened); err != nil {
			return err
		}
		if opened.Dev != e.stat.Dev || opened.Ino != e.stat.Ino {
			return errors.New("created stage directory changed")
		}
		var result error
		for child := range c.entries {
			prefix := key
			if prefix != "" {
				prefix += "/"
			}
			if !strings.HasPrefix(child, prefix) || child == key {
				continue
			}
			rest := strings.TrimPrefix(child, prefix)
			if strings.Contains(rest, "/") {
				continue
			}
			result = errors.Join(result, c.removeEntry(f, path, rest, child))
		}
		if result != nil {
			return result
		}
		if err = syncDirectory(f); err != nil {
			return err
		}
	}
	if err := unix.Fstatat(int(parent.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if st.Dev != e.stat.Dev || st.Ino != e.stat.Ino || (!e.dir && st.Nlink != 1) {
		return errors.New("created stage entry changed")
	}
	flags := 0
	if e.dir {
		flags = unix.AT_REMOVEDIR
	}
	return unix.Unlinkat(int(parent.Fd()), name, flags)
}

func (c *createdStage) directory(parent *os.File, parentPath, name, key string) (*os.File, error) {
	_, exists := c.entries[key]
	var created unix.Stat_t
	if !exists {
		if err := unix.Mkdirat(int(parent.Fd()), name, 0700); err != nil {
			return nil, err
		}
		if err := unix.Fstatat(int(parent.Fd()), name, &created, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return nil, err
		}
		c.entries[key] = createdStageEntry{stat: created, dir: true}
	}
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "created stage directory")
	if !exists {
		var opened unix.Stat_t
		if err = unix.Fstat(fd, &opened); err == nil && (opened.Dev != created.Dev || opened.Ino != created.Ino || opened.Mode&unix.S_IFMT != unix.S_IFDIR) {
			err = errors.New("created stage directory changed")
		}
		if err == nil {
			err = unix.Fchmod(fd, 0700)
		}
	} else {
		var st unix.Stat_t
		if err = unix.Fstat(fd, &st); err == nil {
			want := c.entries[key].stat
			if st.Dev != want.Dev || st.Ino != want.Ino {
				err = errors.New("created stage directory changed")
			}
		}
	}
	if err == nil {
		err = verifyDirectoryIdentity(filepath.Join(parentPath, name), f)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
