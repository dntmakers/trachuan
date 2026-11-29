package ocr

import (
	"errors"
	"os"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func bundleStageName(name string) bool {
	return strings.HasPrefix(name, ".bundle-") && validHex(strings.TrimPrefix(name, ".bundle-"), 32)
}

func removeBundleStage(parent *os.File, name string) error {
	if !bundleStageName(name) {
		return errors.New("invalid bundle stage")
	}
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	dir := os.NewFile(uintptr(fd), "bundle stage")
	defer func() { _ = dir.Close() }()
	if err = cleanStageDirectory(dir, false); err != nil {
		return err
	}
	var a, b unix.Stat_t
	if unix.Fstat(fd, &a) != nil || unix.Fstatat(int(parent.Fd()), name, &b, unix.AT_SYMLINK_NOFOLLOW) != nil || a.Dev != b.Dev || a.Ino != b.Ino {
		return errors.New("bundle stage changed")
	}
	if err = unix.Unlinkat(int(parent.Fd()), name, unix.AT_REMOVEDIR); err != nil {
		return err
	}
	return syncDirectory(parent)
}

func cleanStageDirectory(dir *os.File, images bool) error {
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, name := range names {
		if !images && name == "images" {
			fd, e := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			if e != nil {
				return e
			}
			child := os.NewFile(uintptr(fd), "bundle images")
			e = cleanStageDirectory(child, true)
			_ = child.Close()
			if e != nil {
				return e
			}
			if e = unix.Unlinkat(int(dir.Fd()), name, unix.AT_REMOVEDIR); e != nil {
				return e
			}
			continue
		}
		if !images && name != "manifest.json" && name != "recipe.json" && name != "pages.jsonl" && name != "check.json" {
			return errors.New("invalid stage entry")
		}
		if images && (!strings.HasSuffix(name, ".jpg") || len(name) > 7) {
			return errors.New("invalid stage image")
		}
		fd, e := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if e != nil {
			return e
		}
		file := os.NewFile(uintptr(fd), "bundle stage member")
		var st unix.Stat_t
		e = releaseverify.ValidatePrivateFile(file)
		if e == nil {
			e = unix.Fstat(fd, &st)
		}
		_ = file.Close()
		if e != nil || st.Nlink != 1 {
			return errors.New("invalid stage member")
		}
		if e = unix.Unlinkat(int(dir.Fd()), name, 0); e != nil {
			return e
		}
	}
	return syncDirectory(dir)
}

func cleanBundleStages(dir *os.File) error {
	fd, err := unix.Openat(int(dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	scan := os.NewFile(uintptr(fd), "bundle parent")
	defer func() { _ = scan.Close() }()
	names, err := scan.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, name := range names {
		if bundleStageName(name) {
			if err = removeBundleStage(dir, name); err != nil {
				return err
			}
		}
	}
	return nil
}
