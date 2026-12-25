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
	work     string
	id       string
	files    []*os.File
	held     map[string]*os.File
	syncDir  func(int) error
	syncFile func(*os.File) error

	unlink          func(int, string, int) error
	validatePrivate func(*os.File) error
}

func LockProof(work, id string) (*Locks, error) {
	if !validID(id) {
		return nil, fail(CodeUsage, errors.New("invalid proof id"))
	}
	dir, err := openCheckedDir(work, "proof", id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	fd, err := unix.Openat(int(dir.Fd()), ".lock", unix.O_RDWR|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, openFailure(err)
	}
	file := os.NewFile(uintptr(fd), "proof lock")
	if err = validatePrivateRegular(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err = flock(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	locks := &Locks{work: work, id: id, files: []*os.File{file}, held: map[string]*os.File{}}
	if err = removeStaleStages(int(dir.Fd())); err != nil {
		locks.Close()
		return nil, err
	}
	return locks, nil
}

func (l *Locks) holdsProof(id string) bool {
	return l != nil && len(l.files) > 0 && l.id == id && validID(id)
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

func (l *Locks) ProofLock() *os.File {
	if l == nil || len(l.files) == 0 {
		return nil
	}
	return l.files[0]
}

func (l *Locks) verifyProof(work, id string) error {
	invalid := errors.New("proof lock does not match")
	if !l.holdsProof(id) || l.work != work {
		return fail(CodeInternal, invalid)
	}
	dir, err := openCheckedDir(work, "proof", id)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	var named, held unix.Stat_t
	if err = unix.Fstatat(int(dir.Fd()), ".lock", &named, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fail(CodeInternal, err)
	}
	if uint32(named.Mode)&unix.S_IFMT != unix.S_IFREG {
		return fail(CodeUnsafePath, invalid)
	}
	if err = unix.Fstat(int(l.files[0].Fd()), &held); err != nil {
		return fail(CodeInternal, err)
	}
	if named.Dev != held.Dev || named.Ino != held.Ino {
		return fail(CodeInternal, invalid)
	}
	if err = validatePrivateRegular(l.files[0]); err != nil {
		return err
	}
	return flock(l.files[0])
}

func (l *Locks) Held(rel string) bool { return l != nil && l.held[rel] != nil }

func (l *Locks) ReleaseLock(rel string) *os.File {
	if l == nil {
		return nil
	}
	return l.held[rel]
}

func (l *Locks) Close() {
	if l == nil {
		return
	}
	for i := len(l.files) - 1; i >= 0; i-- {
		_ = l.files[i].Close()
	}
	l.files = nil
	l.held = nil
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
