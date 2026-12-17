//go:build frameworksproof

package proofdb

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	frameworkbuild "danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type journal struct {
	work     string
	proof    string
	proofDir *os.File
	dir      *os.File
	lock     *os.File
}

func openJournal(work, proof string) (_ *journal, result error) {
	if !filepath.IsAbs(work) || filepath.Clean(work) != work || !validID(proof) {
		return nil, fmt.Errorf("invalid proof identity")
	}
	checked, err := frameworkbuild.CheckedDirectory(work)
	if err != nil || checked != work {
		return nil, releaseverify.ErrUnsafePath
	}
	root, err := releaseverify.OpenPrivateDirectory(work)
	if err != nil {
		return nil, err
	}
	if err = root.Close(); err != nil {
		return nil, fmt.Errorf("close work directory: %w", err)
	}
	proofDir, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "proof", proof))
	if err != nil {
		return nil, err
	}
	j := &journal{work: work, proof: proof, proofDir: proofDir}
	defer func() {
		if result != nil {
			_ = j.close()
		}
	}()
	fd, err := unix.Openat(int(proofDir.Fd()), ".lock", unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0600)
	if err != nil {
		return nil, fmt.Errorf("open proof lock: %w", err)
	}
	j.lock = os.NewFile(uintptr(fd), "proof lock")
	if err = releaseverify.ValidatePrivateFile(j.lock); err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || st.Nlink != 1 {
		return nil, fmt.Errorf("invalid proof lock")
	}
	if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, fmt.Errorf("lock proof: %w", err)
	}
	created := false
	if err = unix.Mkdirat(int(proofDir.Fd()), "cleanup", 0700); err == nil {
		created = true
	} else if !errors.Is(err, unix.EEXIST) {
		return nil, fmt.Errorf("create cleanup directory: %w", err)
	}
	dirfd, err := unix.Openat(int(proofDir.Fd()), "cleanup", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open cleanup directory: %w", err)
	}
	j.dir = os.NewFile(uintptr(dirfd), "cleanup directory")
	if err = releaseverify.ValidatePrivateDirectory(j.dir); err != nil {
		return nil, err
	}
	if created {
		if err = j.writeAtomic("next", []byte("0\n"), false); err != nil {
			return nil, err
		}
		if err = proofDir.Sync(); err != nil {
			return nil, fmt.Errorf("sync proof directory: %w", err)
		}
	}
	if err = j.removeTemps(); err != nil {
		return nil, err
	}
	if _, err = j.readNext(); err != nil {
		return nil, err
	}
	return j, nil
}

func (j *journal) close() error {
	var result error
	if j.dir != nil {
		result = errors.Join(result, j.dir.Close())
		j.dir = nil
	}
	if j.lock != nil {
		result = errors.Join(result, j.lock.Close())
		j.lock = nil
	}
	if j.proofDir != nil {
		result = errors.Join(result, j.proofDir.Close())
		j.proofDir = nil
	}
	return result
}

func (j *journal) read(name string) ([]byte, error) {
	fd, err := unix.Openat(int(j.dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open journal file: %w", err)
	}
	f := os.NewFile(uintptr(fd), "journal file")
	defer func() { _ = f.Close() }()
	if err = releaseverify.ValidatePrivateFile(f); err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || st.Nlink != 1 {
		return nil, fmt.Errorf("invalid journal file")
	}
	data, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil {
		return nil, fmt.Errorf("read journal file: %w", err)
	}
	if len(data) > 16384 {
		return nil, fmt.Errorf("journal file too large")
	}
	return data, nil
}

func (j *journal) readNext() (uint32, error) {
	data, err := j.read("next")
	if err != nil {
		return 0, err
	}
	text := strings.TrimSuffix(string(data), "\n")
	n, err := strconv.ParseUint(text, 10, 32)
	if err != nil || strconv.FormatUint(n, 10)+"\n" != string(data) {
		return 0, fmt.Errorf("invalid journal sequence")
	}
	return uint32(n), nil
}

func (j *journal) nextSlot() (uint32, error) {
	n, err := j.readNext()
	if err != nil {
		return 0, err
	}
	if n == ^uint32(0) {
		return 0, fmt.Errorf("journal sequence exhausted")
	}
	if err = j.writeAtomic("next", []byte(strconv.FormatUint(uint64(n)+1, 10)+"\n"), true); err != nil {
		return 0, err
	}
	return n, nil
}
