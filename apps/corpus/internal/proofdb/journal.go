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
	lock     int
}

func openJournal(work, proof string) (*journal, error) {
	return openJournalWithSync(work, proof, (*os.File).Sync)
}

func openJournalWithSync(work, proof string, syncProof func(*os.File) error) (*journal, error) {
	return openJournalWithLock(work, proof, acquireProofLock, syncProof)
}

func openJournalWithLock(work, proof string, lock func(*os.File) (int, error), syncProof func(*os.File) error) (_ *journal, result error) {
	if !filepath.IsAbs(work) || filepath.Clean(work) != work || !validID(proof) {
		return nil, fmt.Errorf("invalid proof identity")
	}
	for _, path := range []string{work, filepath.Join(work, "proof", proof), filepath.Join(work, "proof", proof, "cleanup")} {
		checked, err := frameworkbuild.CheckedDirectory(path)
		if err != nil || checked != path {
			return nil, releaseverify.ErrUnsafePath
		}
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
	j := &journal{work: work, proof: proof, proofDir: proofDir, lock: -1}
	defer func() {
		if result != nil {
			_ = j.close()
		}
	}()
	if j.lock, err = lock(proofDir); err != nil {
		return nil, err
	}
	if err = j.discardInitialization(); err != nil {
		return nil, err
	}
	var cleanupStat unix.Stat_t
	inspectErr := unix.Fstatat(int(proofDir.Fd()), "cleanup", &cleanupStat, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(inspectErr, unix.ENOENT) {
		if err = unix.Mkdirat(int(proofDir.Fd()), ".cleanup-init", 0700); err != nil {
			return nil, fmt.Errorf("create cleanup initialization: %w", err)
		}
		if err = j.openDirectory(".cleanup-init"); err != nil {
			return nil, err
		}
		if err = j.writeAtomic("next", []byte("0\n"), false); err != nil {
			return nil, err
		}
		if err = j.dir.Close(); err != nil {
			j.dir = nil
			return nil, fmt.Errorf("close initialization directory: %w", err)
		}
		j.dir = nil
		if err = unix.Renameat(int(proofDir.Fd()), ".cleanup-init", int(proofDir.Fd()), "cleanup"); err != nil {
			return nil, fmt.Errorf("publish cleanup directory: %w", err)
		}
	} else if inspectErr != nil {
		return nil, fmt.Errorf("inspect cleanup directory: %w", inspectErr)
	}
	if err = j.openDirectory("cleanup"); err != nil {
		return nil, err
	}
	if err = j.removeTemps(); err != nil {
		return nil, err
	}
	if _, err = j.readNext(); err != nil {
		return nil, err
	}
	if err = syncProof(proofDir); err != nil {
		return nil, fmt.Errorf("sync proof directory: %w", err)
	}
	return j, nil
}

func acquireProofLock(proofDir *os.File) (int, error) {
	fd, err := openProofLock(proofDir, unix.O_CREAT)
	if err != nil {
		return -1, err
	}
	if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = unix.Close(fd)
		return -1, fmt.Errorf("lock proof: %w", err)
	}
	return fd, nil
}

func openProofLock(proofDir *os.File, create int) (_ int, result error) {
	fd, err := unix.Openat(int(proofDir.Fd()), ".lock", create|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0600)
	if err != nil {
		var named unix.Stat_t
		if unix.Fstatat(int(proofDir.Fd()), ".lock", &named, unix.AT_SYMLINK_NOFOLLOW) == nil && uint32(named.Mode)&unix.S_IFMT != unix.S_IFREG {
			return -1, releaseverify.ErrUnsafePath
		}
		return -1, fmt.Errorf("open proof lock: %w", err)
	}
	defer func() {
		if result != nil {
			_ = unix.Close(fd)
		}
	}()
	validationFD, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("duplicate proof lock: %w", err)
	}
	validation := os.NewFile(uintptr(validationFD), "proof lock")
	validationErr := releaseverify.ValidatePrivateFile(validation)
	closeErr := validation.Close()
	if validationErr != nil || closeErr != nil {
		return -1, errors.Join(validationErr, closeErr)
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil {
		return -1, fmt.Errorf("inspect proof lock: %w", err)
	}
	if st.Nlink != 1 {
		return -1, releaseverify.ErrUnsafePath
	}
	return fd, nil
}

func (j *journal) openDirectory(name string) error {
	path := filepath.Join(j.work, "proof", j.proof, name)
	checked, err := frameworkbuild.CheckedDirectory(path)
	if err != nil || checked != path {
		return releaseverify.ErrUnsafePath
	}
	fd, err := unix.Openat(int(j.proofDir.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open journal directory: %w", err)
	}
	j.dir = os.NewFile(uintptr(fd), "journal directory")
	return releaseverify.ValidatePrivateDirectory(j.dir)
}

func (j *journal) discardInitialization() error {
	var st unix.Stat_t
	err := unix.Fstatat(int(j.proofDir.Fd()), ".cleanup-init", &st, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect journal initialization: %w", err)
	}
	if err = j.openDirectory(".cleanup-init"); err != nil {
		return err
	}
	if err = j.removeTemps(); err != nil {
		return err
	}
	names, err := j.list()
	if err != nil {
		return err
	}
	for _, name := range names {
		if name != "next" {
			return fmt.Errorf("invalid journal initialization")
		}
		if _, err = j.read(name); err != nil {
			return err
		}
		if err = unix.Unlinkat(int(j.dir.Fd()), name, 0); err != nil {
			return fmt.Errorf("remove initialization file: %w", err)
		}
	}
	if err = j.dir.Close(); err != nil {
		j.dir = nil
		return fmt.Errorf("close initialization directory: %w", err)
	}
	j.dir = nil
	if err = unix.Unlinkat(int(j.proofDir.Fd()), ".cleanup-init", unix.AT_REMOVEDIR); err != nil {
		return fmt.Errorf("remove initialization directory: %w", err)
	}
	return j.proofDir.Sync()
}

func (j *journal) close() error {
	var result error
	if j.dir != nil {
		result = errors.Join(result, j.dir.Close())
		j.dir = nil
	}
	if j.lock >= 0 {
		result = errors.Join(result, unix.Close(j.lock))
		j.lock = -1
	}
	if j.proofDir != nil {
		result = errors.Join(result, j.proofDir.Close())
		j.proofDir = nil
	}
	return result
}

func (j *journal) closeHoldingLock() error {
	j.lock = -1
	return j.close()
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
