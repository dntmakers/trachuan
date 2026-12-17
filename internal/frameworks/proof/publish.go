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
	var st unix.Stat_t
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
	if err = unix.Renameat(dirFD, temp, dirFD, r.Stage); err != nil {
		_ = removeTempDir(dirFD, temp)
		return fail(CodeIO, err)
	}
	syncFn := unix.Fsync
	if locks.syncParent != nil {
		syncFn = locks.syncParent
	}
	if err = syncFn(dirFD); err != nil {
		_ = withdrawStage(dirFD, r.Stage)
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
		return fail(CodeIO, err)
	}
	_ = unix.Unlinkat(sub, "manifest.json", 0)
	file := os.NewFile(uintptr(sub), "withdrawn proof stage")
	entries, readErr := file.ReadDir(-1)
	if readErr == nil {
		for _, entry := range entries {
			if entry.Type().IsRegular() {
				_ = unix.Unlinkat(sub, entry.Name(), 0)
			}
		}
	}
	_ = file.Close()
	if err = unix.Unlinkat(parent, stage, unix.AT_REMOVEDIR); err != nil {
		return fail(CodeIO, err)
	}
	_ = unix.Fsync(parent)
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
