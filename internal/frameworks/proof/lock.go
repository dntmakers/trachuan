//go:build frameworksproof

package proof

import (
	"errors"
	"os"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/build"
	"golang.org/x/sys/unix"
)

type Locks struct {
	work  string
	files []*os.File
	held  map[string]*os.File
}

func LockProof(work, id string) (*Locks, error) {
	if !validID(id) {
		return nil, fail(CodeUsage, errors.New("invalid proof id"))
	}
	dir, err := openPrivateDir(work, "proof", id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(dir) }()
	fd, err := unix.Openat(dir, ".lock", unix.O_RDWR|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, openFailure(err)
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return nil, fail(CodeIO, err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Getuid()) || st.Mode&0o7777 != 0o600 || st.Nlink != 1 {
		_ = unix.Close(fd)
		return nil, fail(CodeUnsafePath, errors.New("invalid proof lock"))
	}
	file := os.NewFile(uintptr(fd), "proof lock")
	if err = flock(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	locks := &Locks{work: work, files: []*os.File{file}, held: map[string]*os.File{}}
	if err = removeStaleStages(dir); err != nil {
		locks.Close()
		return nil, err
	}
	return locks, nil
}

func (l *Locks) LockReleases(rels []string) error {
	sorted := slices.Clone(rels)
	slices.Sort(sorted)
	for _, rel := range slices.Compact(sorted) {
		if l.held[rel] != nil {
			continue
		}
		_, file, err := build.OpenRelease(l.work, rel, false)
		if err != nil {
			if Code(err) == CodeUnsafePath {
				return err
			}
			return fail(CodeIO, err)
		}
		if err = flock(file); err != nil {
			_ = file.Close()
			return err
		}
		l.files = append(l.files, file)
		l.held[rel] = file
	}
	return nil
}

func (l *Locks) Held(rel string) bool { return l.held[rel] != nil }

func (l *Locks) ReleaseLock(rel string) *os.File { return l.held[rel] }

func (l *Locks) Close() {
	for i := len(l.files) - 1; i >= 0; i-- {
		_ = l.files[i].Close()
	}
	l.files = nil
}

func flock(file *os.File) error {
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return fail(CodeLocked, err)
		}
		return fail(CodeIO, err)
	}
	return nil
}

func removeStaleStages(dir int) error {
	sub, err := unix.Dup(dir)
	if err != nil {
		return fail(CodeIO, err)
	}
	file := os.NewFile(uintptr(sub), "proof directory")
	defer func() { _ = file.Close() }()
	entries, err := file.ReadDir(-1)
	if err != nil {
		return fail(CodeIO, err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".tmp-") {
			continue
		}
		if !entry.IsDir() {
			return fail(CodeUnsafePath, errors.New("unexpected temporary proof entry"))
		}
		if err = removeTempDir(dir, entry.Name()); err != nil {
			return err
		}
	}
	return nil
}
