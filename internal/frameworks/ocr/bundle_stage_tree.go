package ocr

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type stageNode struct {
	name     string
	stat     unix.Stat_t
	digest   [32]byte
	limit    int64
	dir      bool
	children []*stageNode
}

func (n *stageNode) open(parent *os.File) (*os.File, error) {
	flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	if n.dir {
		flags |= unix.O_DIRECTORY
	}
	fd, err := unix.Openat(int(parent.Fd()), n.name, flags, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "stage entry")
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil {
		_ = f.Close()
		return nil, err
	}
	if st.Dev != n.stat.Dev || st.Ino != n.stat.Ino || st.Mode != n.stat.Mode || st.Uid != n.stat.Uid || (!n.dir && (st.Nlink != n.stat.Nlink || st.Size != n.stat.Size)) {
		_ = f.Close()
		return nil, errors.New("stage entry changed")
	}
	if err = stageIdentity(parent, n.name, st); err != nil {
		_ = f.Close()
		return nil, err
	}
	if n.dir && releaseverify.ValidatePrivateDirectory(f) != nil {
		_ = f.Close()
		return nil, errors.New("invalid stage directory")
	}
	if !n.dir && releaseverify.ValidatePrivateFile(f) != nil {
		_ = f.Close()
		return nil, errors.New("invalid stage file")
	}
	return f, nil
}

func inspectStageNode(parent, ledger *os.File, device func(*os.File) (uint64, error), name, path string, shape stageShape) (*stageNode, error) {
	dir := path == "" || shape.dirs[path]
	if !dir && !shape.files[path] {
		return nil, errors.New("invalid stage entry")
	}
	flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	if dir {
		flags |= unix.O_DIRECTORY
	}
	fd, err := unix.Openat(int(parent.Fd()), name, flags, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "stage entry")
	defer func() { _ = f.Close() }()
	n := &stageNode{name: name, dir: dir}
	if err = unix.Fstat(fd, &n.stat); err != nil {
		return nil, err
	}
	if err = stageIdentity(parent, name, n.stat); err != nil {
		return nil, err
	}
	if !dir {
		if releaseverify.ValidatePrivateFile(f) != nil || n.stat.Nlink != 1 {
			return nil, errors.New("invalid stage file")
		}
		n.limit = shape.limits[path]
		if n.limit <= 0 || n.stat.Size < 0 || n.stat.Size > n.limit {
			return nil, errors.New("stage file exceeds limit")
		}
		h := sha256.New()
		read, e := io.Copy(h, io.LimitReader(f, n.limit+1))
		if e != nil {
			return nil, e
		}
		if read > n.limit || read != n.stat.Size {
			return nil, errors.New("stage file changed size")
		}
		copy(n.digest[:], h.Sum(nil))
		if err = stageIdentity(parent, name, n.stat); err != nil {
			return nil, err
		}
		return n, nil
	}
	if releaseverify.ValidatePrivateDirectory(f) != nil {
		return nil, errors.New("invalid stage directory")
	}
	if err = sameBundleDevice(device, ledger, f); err != nil {
		return nil, err
	}
	names, e := f.Readdirnames(len(shape.files) + len(shape.dirs) + 1)
	if e != nil && !errors.Is(e, io.EOF) {
		return nil, e
	}
	if len(names) > len(shape.files)+len(shape.dirs) {
		return nil, errors.New("too many stage entries")
	}
	for _, childName := range names {
		childPath := strings.TrimPrefix(path+"/"+childName, "/")
		child, e := inspectStageNode(f, ledger, device, childName, childPath, shape)
		if e != nil {
			return nil, e
		}
		n.children = append(n.children, child)
	}
	return n, nil
}

func (n *stageNode) verify(parent *os.File) error {
	f, err := n.open(parent)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if !n.dir {
		h := sha256.New()
		read, e := io.Copy(h, io.LimitReader(f, n.limit+1))
		if e != nil {
			return e
		}
		if read > n.limit || read != n.stat.Size {
			return errors.New("stage file changed size")
		}
		if !bytes.Equal(h.Sum(nil), n.digest[:]) {
			return errors.New("stage file changed")
		}
		return stageIdentity(parent, n.name, n.stat)
	}
	names, e := f.Readdirnames(len(n.children) + 1)
	if e != nil && !errors.Is(e, io.EOF) {
		return e
	}
	if len(names) != len(n.children) {
		return errors.New("stage entries changed")
	}
	for _, child := range n.children {
		if err = child.verify(f); err != nil {
			return err
		}
	}
	return stageIdentity(parent, n.name, n.stat)
}
func (n *stageNode) remove(parent *os.File) error {
	if err := n.verify(parent); err != nil {
		return err
	}
	if n.dir {
		f, err := n.open(parent)
		if err != nil {
			return err
		}
		for _, child := range n.children {
			if err = child.remove(f); err != nil {
				_ = f.Close()
				return err
			}
		}
		err = syncDirectory(f)
		_ = f.Close()
		if err != nil {
			return err
		}
	}
	if err := stageIdentity(parent, n.name, n.stat); err != nil {
		return err
	}
	flags := 0
	if n.dir {
		flags = unix.AT_REMOVEDIR
	}
	return unix.Unlinkat(int(parent.Fd()), n.name, flags)
}
func (n *stageNode) exact(path string, expected map[string]bool) error {
	if !n.dir {
		if !expected[path] {
			return errors.New("unexpected stage file")
		}
		delete(expected, path)
		return nil
	}
	if path != "" {
		found := false
		for member := range expected {
			if strings.HasPrefix(member, path+"/") {
				found = true
				break
			}
		}
		if !found {
			return errors.New("unexpected stage directory")
		}
	}
	for _, child := range n.children {
		p := child.name
		if path != "" {
			p = path + "/" + p
		}
		if err := child.exact(p, expected); err != nil {
			return err
		}
	}
	if path == "" && len(expected) != 0 {
		return errors.New("missing stage file")
	}
	return nil
}
func (n *stageNode) sync(parent *os.File) error {
	f, err := n.open(parent)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if !n.dir {
		return syncFile(f)
	}
	for _, child := range n.children {
		if err = child.sync(f); err != nil {
			return err
		}
	}
	return syncDirectory(f)
}
func (n *stageNode) verifyBytes(parent *os.File, path string, expected map[string][]byte) error {
	f, err := n.open(parent)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if !n.dir {
		data, ok := expected[path]
		if !ok {
			return errors.New("unexpected stage file")
		}
		got, e := io.ReadAll(io.LimitReader(f, int64(len(data))+1))
		if e != nil {
			return e
		}
		if !bytes.Equal(got, data) {
			return errors.New("stage file changed")
		}
		return nil
	}
	for _, child := range n.children {
		name := child.name
		if path != "" {
			name = path + "/" + name
		}
		if err = child.verifyBytes(f, name, expected); err != nil {
			return err
		}
	}
	return nil
}
