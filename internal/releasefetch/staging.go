package releasefetch

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type staging struct {
	parent, dir        *os.File
	name, target, path string
	published          bool
	pairOnly           bool
	removed            bool
	syncParent         func(*os.File) error
	withdraw           func(int, string, string) error
	removeEntries      func(int, int) error
}

func openDirectory(path string) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("path must be absolute and clean")
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cannot open directory")
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		sticky, checkErr := releaseverify.CheckDirectoryAncestor(fd)
		if checkErr != nil {
			_ = unix.Close(fd)
			return nil, errors.New("unsafe directory ancestor")
		}
		next, openErr := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		_ = unix.Close(fd)
		if openErr != nil {
			return nil, errors.New("unsafe directory path")
		}
		if sticky {
			var st unix.Stat_t
			if unix.Fstat(next, &st) != nil || st.Uid != uint32(os.Getuid()) {
				_ = unix.Close(next)
				return nil, errors.New("unsafe sticky directory child")
			}
		}
		fd = next
	}
	if _, checkErr := releaseverify.CheckDirectoryAncestor(fd); checkErr != nil {
		_ = unix.Close(fd)
		return nil, errors.New("unsafe directory ancestor")
	}
	return os.NewFile(uintptr(fd), "directory"), nil
}
func newStaging(target string) (*staging, error) {
	if !filepath.IsAbs(target) || filepath.Clean(target) != target || target == "/" {
		return nil, errors.New("invalid output path")
	}
	parent, err := openDirectory(filepath.Dir(target))
	if err != nil {
		return nil, err
	}
	name := filepath.Base(target)
	var stat unix.Stat_t
	err = unix.Fstatat(int(parent.Fd()), name, &stat, unix.AT_SYMLINK_NOFOLLOW)
	if !errors.Is(err, unix.ENOENT) {
		_ = parent.Close()
		return nil, errors.New("output already exists or cannot be checked")
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		_ = parent.Close()
		return nil, errors.New("cannot create staging directory")
	}
	stageName := ".release-input-" + hex.EncodeToString(random[:])
	if err = unix.Mkdirat(int(parent.Fd()), stageName, 0700); err != nil {
		_ = parent.Close()
		return nil, errors.New("cannot create staging directory")
	}
	fd, err := unix.Openat(int(parent.Fd()), stageName, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = unix.Unlinkat(int(parent.Fd()), stageName, unix.AT_REMOVEDIR)
		_ = parent.Close()
		return nil, errors.New("cannot open staging directory")
	}
	return &staging{parent: parent, dir: os.NewFile(uintptr(fd), "staging"), name: stageName, target: name, path: filepath.Join(filepath.Dir(target), stageName), syncParent: (*os.File).Sync, withdraw: renameExclusive, removeEntries: removeStagedEntries}, nil
}
func (s *staging) create(name string) (*os.File, error) {
	if name != "manifest.json" && name != "manifest.sigstore.json" && name != "corpus.dump" && name != ".aws-config" {
		return nil, errors.New("invalid output name")
	}
	fd, err := unix.Openat(int(s.dir.Fd()), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, errors.New("cannot create staged file")
	}
	return os.NewFile(uintptr(fd), name), nil
}
func (s *staging) awsConfig(region string) (string, error) {
	data := []byte("[profile trachuan-release-upload]\nregion = " + region + "\ns3 =\n    addressing_style = path\n    signature_version = s3v4\n")
	if err := writeStaged(s, ".aws-config", data); err != nil {
		return "", err
	}
	return filepath.Join(s.path, ".aws-config"), nil
}
func (s *staging) removeAWSConfig() error {
	if err := unix.Unlinkat(int(s.dir.Fd()), ".aws-config", 0); err != nil {
		return errors.New("cannot remove AWS configuration")
	}
	return nil
}
func (s *staging) publish() error {
	if err := checkStagedEntriesForKind(int(s.dir.Fd()), s.pairOnly); err != nil {
		return err
	}
	if err := s.dir.Sync(); err != nil {
		return errors.New("cannot sync staging directory")
	}
	if err := renameExclusive(int(s.parent.Fd()), s.name, s.target); err != nil {
		return errors.New("cannot publish output directory")
	}
	s.published = true
	if err := s.syncParent(s.parent); err != nil {
		if rollbackErr := s.rollbackPublished(); rollbackErr != nil {
			if s.published {
				return errors.Join(errors.New("output published but parent sync failed"), rollbackErr)
			}
			return errors.Join(errors.New("cannot sync output parent"), rollbackErr)
		}
		return errors.New("cannot sync output parent")
	}
	return nil
}
func (s *staging) rollbackPublished() error {
	var held, current unix.Stat_t
	if err := unix.Fstat(int(s.dir.Fd()), &held); err != nil {
		return errors.New("cannot inspect published directory")
	}
	if held.Uid != uint32(os.Getuid()) || uint32(held.Mode)&unix.S_IFMT != unix.S_IFDIR {
		return errors.New("unsafe published directory")
	}
	if err := unix.Fstatat(int(s.parent.Fd()), s.target, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil || held.Dev != current.Dev || held.Ino != current.Ino || current.Uid != held.Uid || uint32(current.Mode)&unix.S_IFMT != unix.S_IFDIR {
		return errors.New("published directory changed before rollback")
	}
	if err := s.withdraw(int(s.parent.Fd()), s.target, s.name); err != nil {
		return errors.New("cannot withdraw published directory")
	}
	s.published = false
	if err := s.removeEntries(int(s.dir.Fd()), 0); err != nil {
		return err
	}
	if err := unix.Unlinkat(int(s.parent.Fd()), s.name, unix.AT_REMOVEDIR); err != nil {
		return errors.New("cannot remove withdrawn staging directory")
	}
	s.removed = true
	return nil
}

func (s *staging) close() error {
	var result error
	if !s.published && !s.removed {
		if err := s.removeEntries(int(s.dir.Fd()), 0); err != nil {
			result = err
		}
	}
	if err := s.dir.Close(); err != nil {
		result = errors.New("cannot close staging directory")
	}
	if !s.published && !s.removed {
		if err := unix.Unlinkat(int(s.parent.Fd()), s.name, unix.AT_REMOVEDIR); err != nil {
			result = errors.New("cannot remove staging directory")
		}
	}
	if err := s.parent.Close(); err != nil {
		result = errors.New("cannot close output parent")
	}
	return result
}
