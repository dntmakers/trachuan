//go:build frameworksproof

package proof

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

var errUncommitted = errors.New("proof stage uncommitted")

func commitRecordName(stage string) string { return ".committed-" + stage }

func manifestDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (l *Locks) dirSync(fd int) error {
	if l.syncDir != nil {
		return l.syncDir(fd)
	}
	return unix.Fsync(fd)
}

func (l *Locks) fileSync(file *os.File) error {
	if l.syncFile != nil {
		return l.syncFile(file)
	}
	return file.Sync()
}

func (l *Locks) unlinkAt(dirFD int, name string, flags int) error {
	if l.unlink != nil {
		return l.unlink(dirFD, name, flags)
	}
	return unix.Unlinkat(dirFD, name, flags)
}

func (l *Locks) validateStageManifest(file *os.File) error {
	if l.validatePrivate != nil {
		return l.validatePrivate(file)
	}
	return validatePrivateRegular(file)
}

func openCommitRecord(dirFD int, stage string) (*os.File, string, error) {
	fd, err := unix.Openat(dirFD, commitRecordName(stage), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil, "", fail(CodeInputChanged, errUncommitted)
	}
	if err != nil {
		return nil, "", openFailure(err)
	}
	file := os.NewFile(uintptr(fd), "proof commit record")
	if err = validatePrivateRegular(file); err != nil {
		_ = file.Close()
		return nil, "", err
	}
	data, err := io.ReadAll(io.LimitReader(file, sha256.Size*2+1))
	if err != nil {
		_ = file.Close()
		return nil, "", fail(CodeIO, err)
	}
	if !isHex64(string(data)) {
		_ = file.Close()
		return nil, "", fail(CodeInputChanged, errors.New("invalid proof commit record"))
	}
	return file, string(data), nil
}

func (l *Locks) verifyCommitted(work, id, stage string, manifest []byte) error {
	dir, err := openCheckedDir(work, "proof", id)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	record, recorded, err := openCommitRecord(int(dir.Fd()), stage)
	if err != nil {
		return err
	}
	defer func() { _ = record.Close() }()
	if recorded != manifestDigest(manifest) {
		return fail(CodeInputChanged, errors.New("proof commit record does not name the manifest"))
	}
	if err = l.fileSync(record); err != nil {
		return fail(CodeIO, err)
	}
	if err = l.dirSync(int(dir.Fd())); err != nil {
		return fail(CodeIO, err)
	}
	return nil
}

func (l *Locks) commitStage(dirFD int, stage string, manifest []byte) error {
	name := commitRecordName(stage)
	fd, err := unix.Openat(dirFD, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return fail(CodeIO, err)
	}
	file := os.NewFile(uintptr(fd), "proof commit record")
	_, err = file.Write([]byte(manifestDigest(manifest)))
	if err == nil {
		err = l.fileSync(file)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = l.dirSync(dirFD)
	}
	if err != nil {
		return l.abandonStage(dirFD, stage, err)
	}
	return nil
}

func (l *Locks) abandonStage(dirFD int, stage string, cause error) error {
	errs := []error{cause}
	if err := l.unlinkAt(dirFD, commitRecordName(stage), 0); err != nil && !errors.Is(err, unix.ENOENT) {
		errs = append(errs, err)
	}
	if err := withdrawStage(dirFD, stage); err != nil {
		errs = append(errs, err)
	}
	if err := l.dirSync(dirFD); err != nil {
		errs = append(errs, err)
	}
	return fail(CodeIO, errors.Join(errs...))
}

func (l *Locks) settleStage(dirFD int, stage string) error {
	stageExists, err := entryExists(dirFD, stage)
	if err != nil {
		return err
	}
	recordExists, err := entryExists(dirFD, commitRecordName(stage))
	if err != nil {
		return err
	}
	if stageExists {
		committed, cErr := l.stageCommitted(dirFD, stage)
		if cErr != nil {
			return cErr
		}
		if committed {
			return fail(CodeIO, errPublished)
		}
	}
	if !stageExists && !recordExists {
		return nil
	}
	if err = unix.Unlinkat(dirFD, commitRecordName(stage), 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return fail(CodeIO, err)
	}
	if err = withdrawStage(dirFD, stage); err != nil {
		return err
	}
	if err = l.dirSync(dirFD); err != nil {
		return fail(CodeIO, err)
	}
	return nil
}

func entryExists(dirFD int, name string) (bool, error) {
	var st unix.Stat_t
	err := unix.Fstatat(dirFD, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return false, nil
	}
	if err != nil {
		return false, fail(CodeIO, err)
	}
	return true, nil
}

func (l *Locks) stageCommitted(dirFD int, stage string) (bool, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(dirFD, stage, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return false, fail(CodeIO, err)
	}
	if uint32(st.Mode)&unix.S_IFMT == unix.S_IFLNK {
		return false, fail(CodeUnsafePath, errors.New("proof stage path is a symlink"))
	}
	record, recorded, err := openCommitRecord(dirFD, stage)
	if err != nil {
		if Code(err) == CodeIO {
			return false, err
		}
		return false, nil
	}
	_ = record.Close()
	actual, ok, err := l.stageManifestDigest(dirFD, stage)
	if err != nil {
		return false, err
	}
	return ok && actual == recorded, nil
}

func (l *Locks) stageManifestDigest(dirFD int, stage string) (string, bool, error) {
	sub, err := unix.Openat(dirFD, stage, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", false, openFailure(err)
	}
	defer func() { _ = unix.Close(sub) }()
	fd, err := unix.Openat(sub, "manifest.json", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ELOOP) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fail(CodeIO, err)
	}
	file := os.NewFile(uintptr(fd), "proof stage manifest")
	defer func() { _ = file.Close() }()
	if err = l.validateStageManifest(file); err != nil {
		if Code(err) == CodeIO {
			return "", false, err
		}
		return "", false, nil
	}
	sum := sha256.New()
	if _, err = io.Copy(sum, file); err != nil {
		return "", false, fail(CodeIO, err)
	}
	return hex.EncodeToString(sum.Sum(nil)), true, nil
}
