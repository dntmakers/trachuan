package ocr

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type stageEntry struct {
	name string
	stat unix.Stat_t
	file *os.File
}
type checkedStage struct {
	dir, images       *os.File
	files, imageFiles []stageEntry
	imageStat         unix.Stat_t
}

func bundleStageName(name string) bool {
	return strings.HasPrefix(name, ".bundle-") && validHex(strings.TrimPrefix(name, ".bundle-"), 32)
}
func stageIdentity(dir *os.File, name string, expected unix.Stat_t) error {
	var st unix.Stat_t
	if unix.Fstatat(int(dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil || st.Dev != expected.Dev || st.Ino != expected.Ino || st.Mode != expected.Mode || (st.Mode&unix.S_IFMT == unix.S_IFREG && st.Nlink != expected.Nlink) {
		return errors.New("bundle stage entry changed")
	}
	return nil
}
func stageFileIdentity(dir *os.File, entry stageEntry) error {
	var current unix.Stat_t
	if releaseverify.ValidatePrivateFile(entry.file) != nil || unix.Fstat(int(entry.file.Fd()), &current) != nil || current.Dev != entry.stat.Dev || current.Ino != entry.stat.Ino || current.Nlink != 1 {
		return errors.New("bundle stage file changed")
	}
	return stageIdentity(dir, entry.name, current)
}

func inspectStageFiles(dir *os.File, images bool) (entries []stageEntry, hasImages bool, result error) {
	var opened []*os.File
	defer func() {
		if result != nil {
			for _, file := range opened {
				_ = file.Close()
			}
		}
	}()
	limit := 6
	if images {
		limit = maxPages + 1
	}
	names, err := dir.Readdirnames(limit)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	if len(names) >= limit {
		return nil, false, errors.New("too many stage entries")
	}
	entries = make([]stageEntry, 0, len(names))
	for _, name := range names {
		if !images && name == "images" {
			hasImages = true
			continue
		}
		if !images && name != "manifest.json" && name != "recipe.json" && name != "pages.jsonl" && name != "check.json" {
			return nil, false, errors.New("invalid stage entry")
		}
		if images && (!strings.HasSuffix(name, ".jpg") || len(name) > 7) {
			return nil, false, errors.New("invalid stage image")
		}
		fd, e := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if e != nil {
			return nil, false, e
		}
		f := os.NewFile(uintptr(fd), "bundle stage member")
		opened = append(opened, f)
		var stat unix.Stat_t
		e = releaseverify.ValidatePrivateFile(f)
		if e == nil {
			e = unix.Fstat(fd, &stat)
		}
		if e != nil || stat.Nlink != 1 {
			return nil, false, errors.New("invalid stage member")
		}
		if e = stageIdentity(dir, name, stat); e != nil {
			return nil, false, e
		}
		entries = append(entries, stageEntry{name: name, stat: stat, file: f})
	}
	return entries, hasImages, nil
}
func inspectBundleStage(parent, ledger *os.File, device func(*os.File) (uint64, error), parentPath, name string) (*checkedStage, error) {
	if !bundleStageName(name) {
		return nil, errors.New("invalid bundle stage")
	}
	path := filepath.Join(parentPath, name)
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return nil, err
	}
	stage := &checkedStage{dir: dir}
	fail := func(e error) (*checkedStage, error) {
		for _, entry := range stage.files {
			_ = entry.file.Close()
		}
		if stage.images != nil {
			_ = stage.images.Close()
		}
		_ = dir.Close()
		return nil, e
	}
	if err = sameBundleDevice(device, ledger, parent, dir); err != nil {
		return fail(err)
	}
	var st unix.Stat_t
	if unix.Fstat(int(dir.Fd()), &st) != nil || stageIdentity(parent, name, st) != nil {
		return fail(errors.New("bundle stage changed"))
	}
	var hasImages bool
	stage.files, hasImages, err = inspectStageFiles(dir, false)
	if err != nil {
		return fail(err)
	}
	if hasImages {
		stage.images, err = releaseverify.OpenPrivateDirectory(filepath.Join(path, "images"))
		if err != nil {
			return fail(err)
		}
		if err = sameBundleDevice(device, ledger, stage.images); err != nil {
			return fail(err)
		}
		if unix.Fstat(int(stage.images.Fd()), &stage.imageStat) != nil || stageIdentity(dir, "images", stage.imageStat) != nil {
			return fail(errors.New("bundle images changed"))
		}
		stage.imageFiles, _, err = inspectStageFiles(stage.images, true)
		if err != nil {
			return fail(err)
		}
	}
	return stage, nil
}
func removeEmptyCreatedStage(parent *os.File, name string, created unix.Stat_t) error {
	var current unix.Stat_t
	if !bundleStageName(name) || unix.Fstatat(int(parent.Fd()), name, &current, unix.AT_SYMLINK_NOFOLLOW) != nil || current.Dev != created.Dev || current.Ino != created.Ino || current.Mode&unix.S_IFMT != unix.S_IFDIR || current.Uid != created.Uid {
		return errors.New("created bundle stage replaced")
	}
	if err := unix.Unlinkat(int(parent.Fd()), name, unix.AT_REMOVEDIR); err != nil {
		return err
	}
	return syncDirectory(parent)
}

func removeBundleStage(parent, ledger *os.File, device func(*os.File) (uint64, error), parentPath, name string, expected *unix.Stat_t) error {
	stage, err := inspectBundleStage(parent, ledger, device, parentPath, name)
	if err != nil {
		return err
	}
	defer func() {
		for _, entry := range append(stage.files, stage.imageFiles...) {
			_ = entry.file.Close()
		}
		if stage.images != nil {
			_ = stage.images.Close()
		}
		_ = stage.dir.Close()
	}()
	if expected != nil {
		var opened unix.Stat_t
		if unix.Fstat(int(stage.dir.Fd()), &opened) != nil || opened.Dev != expected.Dev || opened.Ino != expected.Ino {
			return errors.New("created bundle stage replaced")
		}
	}
	for _, entry := range stage.imageFiles {
		if err = stageFileIdentity(stage.images, entry); err != nil {
			return err
		}
		if err = unix.Unlinkat(int(stage.images.Fd()), entry.name, 0); err != nil {
			return err
		}
	}
	if stage.images != nil {
		if err = syncDirectory(stage.images); err != nil {
			return err
		}
		if err = stageIdentity(stage.dir, "images", stage.imageStat); err != nil {
			return err
		}
		if err = unix.Unlinkat(int(stage.dir.Fd()), "images", unix.AT_REMOVEDIR); err != nil {
			return err
		}
	}
	for _, entry := range stage.files {
		if err = stageFileIdentity(stage.dir, entry); err != nil {
			return err
		}
		if err = unix.Unlinkat(int(stage.dir.Fd()), entry.name, 0); err != nil {
			return err
		}
	}
	if err = syncDirectory(stage.dir); err != nil {
		return err
	}
	var st unix.Stat_t
	if unix.Fstat(int(stage.dir.Fd()), &st) != nil || stageIdentity(parent, name, st) != nil {
		return errors.New("bundle stage changed")
	}
	if err = unix.Unlinkat(int(parent.Fd()), name, unix.AT_REMOVEDIR); err != nil {
		return err
	}
	return syncDirectory(parent)
}
func cleanBundleStages(dir, ledger *os.File, device func(*os.File) (uint64, error), parentPath string) error {
	for {
		fd, err := unix.Openat(int(dir.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
		scan := os.NewFile(uintptr(fd), "bundle parent")
		stages := make([]string, 0, 128)
		for len(stages) < 128 {
			names, e := scan.Readdirnames(128)
			for _, name := range names {
				if bundleStageName(name) {
					stages = append(stages, name)
					if len(stages) == 128 {
						break
					}
				}
			}
			if errors.Is(e, io.EOF) {
				break
			}
			if e != nil {
				_ = scan.Close()
				return e
			}
		}
		_ = scan.Close()
		if len(stages) == 0 {
			return nil
		}
		for _, name := range stages {
			if err = removeBundleStage(dir, ledger, device, parentPath, name, nil); err != nil {
				return err
			}
		}
	}
}
