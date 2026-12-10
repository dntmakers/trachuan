package batchapi

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

const retainedStagingPrefix = ".staging-"

type retentionChecks struct {
	open           func(home string, suffix []string, create bool) (*os.File, error)
	checkDirectory func(*os.File) error
	checkFile      func(*os.File) error
}

func (c retentionChecks) withDefaults() retentionChecks {
	if c.open == nil {
		c.open = releaseverify.OpenManagedDirectory
	}
	if c.checkDirectory == nil {
		c.checkDirectory = releaseverify.ValidatePrivateDirectory
	}
	if c.checkFile == nil {
		c.checkFile = releaseverify.ValidatePrivateFile
	}
	return c
}

type retainedStore struct {
	home   string
	checks retentionChecks
}

type retainedCopy struct {
	name  string
	files AuthorizationFiles
}

func retainedPath() []string {
	return []string{"Library", "Application Support", "trachuan", "workshop-contracts", releaseverify.BatchResponseV2}
}

func (s retainedStore) open(create bool) (*os.File, bool, error) {
	checks := s.checks.withDefaults()
	if !create {
		if _, err := os.Lstat(filepath.Join(append([]string{s.home}, retainedPath()...)...)); errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
	}
	dir, err := checks.open(s.home, retainedPath(), create)
	if err != nil {
		return nil, false, contractCause(CodeRetentionFailed, "open the retained authorizations", err)
	}
	return dir, true, nil
}

func (s retainedStore) siblings() ([]retainedCopy, error) {
	dir, present, err := s.open(false)
	if err != nil || !present {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, contractCause(CodeRetentionFailed, "list the retained authorizations", err)
	}
	var copies []retainedCopy
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if !lowerHexID(name, 32) {
			return nil, contractError(CodeRetentionFailed, "the retained authorizations hold an unrecognized entry")
		}
		files, readErr := s.read(dir, name)
		if readErr != nil {
			return nil, readErr
		}
		copies = append(copies, retainedCopy{name: name, files: files})
	}
	slices.SortFunc(copies, func(a, b retainedCopy) int { return strings.Compare(a.name, b.name) })
	return copies, nil
}

func (s retainedStore) read(parent *os.File, name string) (AuthorizationFiles, error) {
	checks := s.checks.withDefaults()
	failed := func(detail string, cause error) (AuthorizationFiles, error) {
		return AuthorizationFiles{}, contractCause(CodeRetentionFailed, "retained authorization "+name+": "+detail, cause)
	}
	dir, err := openAt(parent, name, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return failed("open", err)
	}
	defer func() { _ = dir.Close() }()
	if err = checks.checkDirectory(dir); err != nil {
		return failed("check the directory", err)
	}
	var files AuthorizationFiles
	layout := files.layout()
	if err = exactEntries(dir, layout); err != nil {
		return failed("check the entries", err)
	}
	for _, f := range layout {
		if *f.data, err = readAuthorizationFile(dir, f.name, f.limit, checks.checkFile); err != nil {
			return failed(f.name, err)
		}
	}
	return files, nil
}

func (s retainedStore) publish(auth *releaseverify.WorkshopAuthorization) (published bool, result error) {
	name := auth.ManifestSHA256
	if !lowerHexID(name, 32) {
		return false, contractError(CodeRetentionFailed, "the authorization identity is not a SHA-256")
	}
	parent, _, err := s.open(true)
	if err != nil {
		return false, err
	}
	defer func() { _ = parent.Close() }()
	want := AuthorizationFiles{Manifest: auth.ManifestBytes, Bundle: auth.BundleBytes, HostBundle: auth.HostBundle}
	if exists, compareErr := s.compare(parent, name, want); exists || compareErr != nil {
		return false, compareErr
	}
	var suffix [8]byte
	if _, err = rand.Read(suffix[:]); err != nil {
		return false, contractCause(CodeRetentionFailed, "name the staging directory", err)
	}
	stage := retainedStagingPrefix + hex.EncodeToString(suffix[:])
	if err = ignoringEINTR(func() error { return unix.Mkdirat(int(parent.Fd()), stage, 0700) }); err != nil {
		return false, contractCause(CodeRetentionFailed, "create the staging directory", err)
	}
	installed := false
	defer func() {
		if !installed {
			if removeErr := removeStaging(parent, stage, want); removeErr != nil {
				result = errors.Join(result, contractCause(CodeRetentionFailed, "remove the staging directory", removeErr))
			}
		}
	}()
	if err = s.stage(parent, stage, want); err != nil {
		return false, contractCause(CodeRetentionFailed, "stage the retained authorization", err)
	}
	err = ignoringEINTR(func() error { return renameNoReplace(int(parent.Fd()), stage, name) })
	if errors.Is(err, unix.EEXIST) || errors.Is(err, unix.ENOTEMPTY) {
		_, compareErr := s.compare(parent, name, want)
		return false, compareErr
	}
	if err != nil {
		return false, contractCause(CodeRetentionFailed, "install the retained authorization", err)
	}
	installed = true
	if err = parent.Sync(); err != nil {
		return true, contractCause(CodeRetentionFailed, "sync the retained authorizations", err)
	}
	return true, nil
}

func (s retainedStore) compare(parent *os.File, name string, want AuthorizationFiles) (bool, error) {
	var st unix.Stat_t
	statErr := ignoringEINTR(func() error { return unix.Fstatat(int(parent.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW) })
	if errors.Is(statErr, unix.ENOENT) {
		return false, nil
	}
	got, err := s.read(parent, name)
	if err != nil {
		return true, err
	}
	if !got.equal(want) {
		return true, contractError(CodeRetentionFailed, "retained authorization "+name+" holds other bytes")
	}
	return true, nil
}

func (s retainedStore) stage(parent *os.File, stage string, files AuthorizationFiles) error {
	checks := s.checks.withDefaults()
	var created unix.Stat_t
	if err := ignoringEINTR(func() error { return unix.Fstatat(int(parent.Fd()), stage, &created, unix.AT_SYMLINK_NOFOLLOW) }); err != nil {
		return err
	}
	dir, err := openAt(parent, stage, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	var opened unix.Stat_t
	if err = ignoringEINTR(func() error { return unix.Fstat(int(dir.Fd()), &opened) }); err != nil || opened.Dev != created.Dev || opened.Ino != created.Ino {
		return errors.New("the staging directory changed")
	}
	if err = checks.checkDirectory(dir); err != nil {
		return err
	}
	for _, f := range files.layout() {
		if err = writeRetainedFile(dir, f.name, *f.data, checks.checkFile); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return dir.Sync()
}

func writeRetainedFile(dir *os.File, name string, data []byte, check func(*os.File) error) error {
	f, err := openAt(dir, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = check(f)
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func removeStaging(parent *os.File, stage string, files AuthorizationFiles) error {
	dir, err := openAt(parent, stage, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return err
	}
	for _, f := range files.layout() {
		if unlinkErr := ignoringEINTR(func() error { return unix.Unlinkat(int(dir.Fd()), f.name, 0) }); unlinkErr != nil && !errors.Is(unlinkErr, unix.ENOENT) {
			err = errors.Join(err, unlinkErr)
		}
	}
	if err = errors.Join(err, dir.Close()); err != nil {
		return err
	}
	return ignoringEINTR(func() error { return unix.Unlinkat(int(parent.Fd()), stage, unix.AT_REMOVEDIR) })
}
