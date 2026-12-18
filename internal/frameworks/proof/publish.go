//go:build frameworksproof

package proof

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

var errPublished = errors.New("proof stage already published")

func unsettledMarker(stage string) string { return ".unsettled-" + stage }

func checkStageUnsettled(work, id, stage string) error {
	dir, err := openCheckedDir(work, "proof", id)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	var st unix.Stat_t
	err = unix.Fstatat(int(dir.Fd()), unsettledMarker(stage), &st, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return fail(CodeIO, err)
	}
	if uint32(st.Mode)&unix.S_IFMT == unix.S_IFLNK {
		return fail(CodeUnsafePath, errors.New("unsettled stage marker is a symlink"))
	}
	return fail(CodeInputChanged, errors.New("proof stage publication unsettled"))
}

func Publish(ctx context.Context, locks *Locks, r Record, allowed Roots, files map[string][]byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validID(r.ID) || !validStage(r.Stage) || allowed.ID != r.ID {
		return fail(CodeInternal, errors.New("invalid record identity"))
	}
	if !locks.holdsProof(r.ID) {
		return fail(CodeLocked, errors.New("proof lock is not held"))
	}
	dir, err := openCheckedDir(locks.work, "proof", r.ID)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	dirFD := int(dir.Fd())
	syncFn := unix.Fsync
	if locks.syncParent != nil {
		syncFn = locks.syncParent
	}
	withdrawFn := withdrawStage
	if locks.withdrawStage != nil {
		withdrawFn = locks.withdrawStage
	}
	unlinkFn := func(fd int, name string) error { return unix.Unlinkat(fd, name, 0) }
	if locks.unlinkMarker != nil {
		unlinkFn = locks.unlinkMarker
	}
	createFn := writeSynced
	if locks.createMarker != nil {
		createFn = locks.createMarker
	}
	marker := unsettledMarker(r.Stage)
	var st unix.Stat_t
	if err = unix.Fstatat(dirFD, marker, &st, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if uint32(st.Mode)&unix.S_IFMT == unix.S_IFLNK {
			return fail(CodeUnsafePath, errors.New("unsettled stage marker is a symlink"))
		}
		if err = recoverUnsettledStage(dirFD, r.Stage, marker, withdrawFn, syncFn); err != nil {
			return err
		}
	} else if !errors.Is(err, unix.ENOENT) {
		return fail(CodeIO, err)
	}
	if err = unix.Fstatat(dirFD, r.Stage, &st, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if uint32(st.Mode)&unix.S_IFMT == unix.S_IFLNK {
			return fail(CodeUnsafePath, errors.New("proof stage path is a symlink"))
		}
		return fail(CodeIO, errPublished)
	} else if !errors.Is(err, unix.ENOENT) {
		return fail(CodeIO, err)
	}
	suffix := make([]byte, 8)
	if _, err = rand.Read(suffix); err != nil {
		return fail(CodeInternal, err)
	}
	temp := ".tmp-" + r.Stage + "-" + hex.EncodeToString(suffix)
	if err = unix.Mkdirat(dirFD, temp, 0o700); err != nil {
		return fail(CodeIO, err)
	}
	if err = stageRecord(ctx, dirFD, temp, r, allowed, files); err != nil {
		_ = removeTempDir(dirFD, temp)
		return err
	}
	if err = createFn(dirFD, marker, []byte(r.Stage+"\n")); err != nil {
		_ = removeTempDir(dirFD, temp)
		return err
	}
	if err = unix.Fsync(dirFD); err != nil {
		_ = unix.Unlinkat(dirFD, marker, 0)
		_ = removeTempDir(dirFD, temp)
		return fail(CodeIO, err)
	}
	if err = unix.Renameat(dirFD, temp, dirFD, r.Stage); err != nil {
		_ = unix.Unlinkat(dirFD, marker, 0)
		_ = removeTempDir(dirFD, temp)
		return fail(CodeIO, err)
	}
	if syncErr := syncFn(dirFD); syncErr != nil {
		if wErr := withdrawFn(dirFD, r.Stage); wErr != nil {
			return fail(CodeIO, errors.Join(syncErr, wErr))
		}
		if uErr := unix.Unlinkat(dirFD, marker, 0); uErr != nil && !errors.Is(uErr, unix.ENOENT) {
			return fail(CodeIO, errors.Join(syncErr, uErr))
		}
		if fErr := unix.Fsync(dirFD); fErr != nil {
			return fail(CodeIO, errors.Join(syncErr, fErr))
		}
		return fail(CodeIO, syncErr)
	}
	if err = unlinkFn(dirFD, marker); err != nil {
		return abortUncommittedStage(dirFD, r.Stage, marker, err, createFn, withdrawFn, syncFn)
	}
	if err = syncFn(dirFD); err != nil {
		return abortUncommittedStage(dirFD, r.Stage, marker, err, createFn, withdrawFn, syncFn)
	}
	return nil
}

func abortUncommittedStage(dirFD int, stage, marker string, commitErr error, createFn func(int, string, []byte) error, withdrawFn func(int, string) error, syncFn func(int) error) error {
	restoreErr := ensureUnsettledMarker(dirFD, marker, stage, createFn, syncFn)
	if restoreErr == nil {
		return fail(CodeIO, commitErr)
	}
	errs := []error{commitErr, restoreErr}
	if wErr := withdrawFn(dirFD, stage); wErr != nil {
		errs = append(errs, wErr)
	} else if fErr := unix.Fsync(dirFD); fErr != nil {
		errs = append(errs, fErr)
	}
	return fail(CodeIO, errors.Join(errs...))
}

func ensureUnsettledMarker(dirFD int, marker, stage string, createFn func(int, string, []byte) error, syncFn func(int) error) error {
	if err := createFn(dirFD, marker, []byte(stage+"\n")); err != nil && !errors.Is(err, unix.EEXIST) {
		return err
	}
	return syncFn(dirFD)
}

func recoverUnsettledStage(dirFD int, stage, marker string, withdrawFn func(int, string) error, syncFn func(int) error) error {
	fd, err := unix.Openat(dirFD, marker, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return openFailure(err)
	}
	markerFile := os.NewFile(uintptr(fd), "unsettled proof marker")
	valErr := validatePrivateRegular(markerFile)
	_ = markerFile.Close()
	if valErr != nil {
		return valErr
	}
	if err = withdrawFn(dirFD, stage); err != nil {
		return fail(CodeIO, err)
	}
	if err = unix.Unlinkat(dirFD, marker, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return fail(CodeIO, err)
	}
	if err = syncFn(dirFD); err != nil {
		return fail(CodeIO, err)
	}
	return nil
}

func stageRecord(ctx context.Context, dir int, temp string, r Record, allowed Roots, files map[string][]byte) error {
	stageDir, err := unix.Openat(dir, temp, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(CodeIO, err)
	}
	defer func() { _ = unix.Close(stageDir) }()
	prefix := stagePrefix(r.ID, r.Stage)
	r.Outputs = map[string]Member{}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if err = ctx.Err(); err != nil {
			return err
		}
		if !validKey(name) || strings.Contains(name, "/") || name == "manifest.json" {
			return fail(CodeUnsafePath, errors.New("invalid stage member name"))
		}
		r.Outputs[prefix+name] = memberOf(files[name])
	}
	if err = r.checkKeys(allowed); err != nil {
		return err
	}
	for _, name := range names {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = writeSynced(stageDir, name, files[name]); err != nil {
			return err
		}
	}
	raw, err := EncodeRecord(r)
	if err != nil {
		return err
	}
	if err = writeSynced(stageDir, "manifest.json", raw); err != nil {
		return err
	}
	if err = unix.Fsync(stageDir); err != nil {
		return fail(CodeIO, err)
	}
	return nil
}

func writeSynced(dir int, name string, data []byte) error {
	fd, err := unix.Openat(dir, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return fail(CodeIO, err)
	}
	file := os.NewFile(uintptr(fd), "proof stage member")
	if _, err = file.Write(data); err != nil {
		_ = file.Close()
		return fail(CodeIO, err)
	}
	if err = file.Sync(); err != nil {
		_ = file.Close()
		return fail(CodeIO, err)
	}
	if err = file.Close(); err != nil {
		return fail(CodeIO, err)
	}
	return nil
}

func withdrawStage(parent int, stage string) error {
	sub, err := unix.Openat(parent, stage, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return fail(CodeIO, err)
	}
	if err = unix.Unlinkat(sub, "manifest.json", 0); err != nil && !errors.Is(err, unix.ENOENT) {
		_ = unix.Close(sub)
		return fail(CodeIO, err)
	}
	file := os.NewFile(uintptr(sub), "withdrawn proof stage")
	entries, readErr := file.ReadDir(-1)
	if readErr != nil {
		_ = file.Close()
		return fail(CodeIO, readErr)
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			_ = file.Close()
			return fail(CodeUnsafePath, errors.New("unexpected withdrawn stage entry"))
		}
		if err = unix.Unlinkat(sub, entry.Name(), 0); err != nil && !errors.Is(err, unix.ENOENT) {
			_ = file.Close()
			return fail(CodeIO, err)
		}
	}
	if err = file.Close(); err != nil {
		return fail(CodeIO, err)
	}
	if err = unix.Unlinkat(parent, stage, unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
		return fail(CodeIO, err)
	}
	return nil
}

func removeTempDir(dir int, name string) error {
	sub, err := unix.Openat(dir, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(CodeIO, err)
	}
	file := os.NewFile(uintptr(sub), "proof temporary stage")
	entries, err := file.ReadDir(-1)
	if err == nil {
		for _, entry := range entries {
			if !entry.Type().IsRegular() {
				_ = file.Close()
				return fail(CodeUnsafePath, errors.New("unexpected temporary stage entry"))
			}
			if err = unix.Unlinkat(sub, entry.Name(), 0); err != nil {
				break
			}
		}
	}
	_ = file.Close()
	if err != nil {
		return fail(CodeIO, err)
	}
	if err = unix.Unlinkat(dir, name, unix.AT_REMOVEDIR); err != nil {
		return fail(CodeIO, err)
	}
	return nil
}
