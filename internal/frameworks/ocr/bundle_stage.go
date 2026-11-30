package ocr

import (
	"errors"
	"io"
	"os"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type stageEntry struct {
	name string
	stat unix.Stat_t
	file *os.File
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

func removeEmptyCreatedStage(parent *os.File, name string, created unix.Stat_t) error {
	var current unix.Stat_t
	if !bundleStageName(name) || unix.Fstatat(int(parent.Fd()), name, &current, unix.AT_SYMLINK_NOFOLLOW) != nil || current.Dev != created.Dev || current.Ino != created.Ino || current.Mode&unix.S_IFMT != unix.S_IFDIR || current.Uid != created.Uid {
		return errors.New("created bundle stage replaced")
	}
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), "created bundle stage")
	defer func() { _ = f.Close() }()
	var opened unix.Stat_t
	if releaseverify.ValidatePrivateDirectory(f) != nil || unix.Fstat(fd, &opened) != nil || opened.Dev != created.Dev || opened.Ino != created.Ino {
		return errors.New("invalid created bundle stage")
	}
	if err := stageIdentity(parent, name, opened); err != nil {
		return err
	}
	if err := unix.Unlinkat(int(parent.Fd()), name, unix.AT_REMOVEDIR); err != nil {
		return err
	}
	return syncDirectory(parent)
}

func removeBundleStage(parent, ledger *os.File, device func(*os.File) (uint64, error), parentPath, name string, expected *unix.Stat_t, shape stageShape) error {
	if !bundleStageName(name) {
		return errors.New("invalid bundle stage")
	}
	stage, err := inspectStageNode(parent, ledger, device, name, "", shape)
	if err != nil {
		return err
	}
	if expected != nil && (stage.stat.Dev != expected.Dev || stage.stat.Ino != expected.Ino) {
		return errors.New("created bundle stage replaced")
	}
	if err = stage.remove(parent); err != nil {
		return err
	}
	return syncDirectory(parent)
}
func cleanBundleStages(dir, ledger *os.File, device func(*os.File) (uint64, error), parentPath string, shape stageShape) error {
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
			if err = removeBundleStage(dir, ledger, device, parentPath, name, nil, shape); err != nil {
				return err
			}
		}
	}
}
