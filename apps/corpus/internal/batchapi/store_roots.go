package batchapi

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/config"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

const (
	StoreMarkerName     = "batch-response-contract.json"
	markerStagingPrefix = ".batch-response-contract-"
	maxMarkerBytes      = 1 << 10
)

type StoreRoots struct {
	OCR              string
	Submissions      string
	CheckPrivateFile func(*os.File) error
}

type StoreMarker struct {
	Exists   bool
	Baseline int64
}

func ResolveStoreRoots(cfg config.Config, getenv func(string) string) (StoreRoots, error) {
	paths := map[string]string{"CORPUS_OCR_STORE": getenv("CORPUS_OCR_STORE"), "CORPUS_SUBMISSIONS_DIR": getenv("CORPUS_SUBMISSIONS_DIR"), "CORPUS_CHECKPOINT_DIR": cfg.CheckpointDir}
	resolved := map[string]string{}
	for name, path := range paths {
		if path == "" || !filepath.IsAbs(path) {
			return StoreRoots{}, contractError(CodeGuardMissing, name+" must be an absolute path")
		}
		root, err := resolveExisting(path)
		if err != nil {
			return StoreRoots{}, contractError(CodeGuardMissing, "resolve "+name)
		}
		resolved[name] = root
	}
	artifacts, err := resolveExisting(cfg.Artifacts)
	if err != nil {
		return StoreRoots{}, contractError(CodeGuardMissing, "resolve CORPUS_ARTIFACTS")
	}
	roots := StoreRoots{OCR: resolved["CORPUS_OCR_STORE"], Submissions: resolved["CORPUS_SUBMISSIONS_DIR"]}
	for _, excluded := range []string{resolved["CORPUS_CHECKPOINT_DIR"], artifacts} {
		if within(excluded, roots.Submissions) {
			return StoreRoots{}, contractError(CodeGuardMissing, "CORPUS_SUBMISSIONS_DIR must be outside checkpoints and checkpointed artifacts")
		}
	}
	if within(roots.OCR, roots.Submissions) || within(roots.Submissions, roots.OCR) {
		return StoreRoots{}, contractError(CodeGuardMissing, "store roots must be disjoint")
	}
	return roots, nil
}

func resolveExisting(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	var suffix []string
	for {
		resolved, resolveErr := filepath.EvalSymlinks(abs)
		if resolveErr == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, nil
		}
		if !errors.Is(resolveErr, os.ErrNotExist) {
			return "", resolveErr
		}
		if _, statErr := os.Lstat(abs); statErr == nil {
			return "", fmt.Errorf("path ends in a symlink that does not resolve")
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return "", resolveErr
		}
		suffix = append(suffix, filepath.Base(abs))
		abs = parent
	}
}

func within(parent, path string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

func markerBytes(baseline int64) []byte {
	return []byte(`{"baseline_sequence":` + strconv.FormatInt(baseline, 10) + `,"contract":"batch_response_v2"}` + "\n")
}

func ReadStoreMarker(root string, check func(*os.File) error) (StoreMarker, error) {
	dir, err := os.Open(root)
	if errors.Is(err, os.ErrNotExist) {
		return StoreMarker{}, nil
	}
	if err != nil {
		return StoreMarker{}, contractError(CodeMarkerInvalid, "open store root")
	}
	defer func() { _ = dir.Close() }()
	if info, statErr := dir.Stat(); statErr != nil || !info.IsDir() {
		return StoreMarker{}, contractError(CodeMarkerInvalid, "store root is not a directory")
	}
	var st unix.Stat_t
	err = ignoringEINTR(func() error { return unix.Fstatat(int(dir.Fd()), StoreMarkerName, &st, unix.AT_SYMLINK_NOFOLLOW) })
	if errors.Is(err, unix.ENOENT) {
		return StoreMarker{}, nil
	}
	if err != nil {
		return StoreMarker{}, contractError(CodeMarkerInvalid, "inspect store marker")
	}
	marker := StoreMarker{Exists: true}
	f, err := openAt(dir, StoreMarkerName, unix.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return marker, contractError(CodeMarkerInvalid, "open store marker")
	}
	defer func() { _ = f.Close() }()
	data, err := readMarker(f, check)
	if err != nil {
		return marker, err
	}
	text, ok := strings.CutPrefix(string(data), `{"baseline_sequence":`)
	digits, rest, found := strings.Cut(text, ",")
	baseline, valid := TokenInteger([]byte(digits), 1)
	if !ok || !found || !valid || rest == "" || !bytes.Equal(data, markerBytes(baseline)) {
		return marker, contractError(CodeMarkerInvalid, "store marker bytes differ")
	}
	marker.Baseline = baseline
	return marker, nil
}

func readMarker(f *os.File, check func(*os.File) error) ([]byte, error) {
	var st unix.Stat_t
	if err := ignoringEINTR(func() error { return unix.Fstat(int(f.Fd()), &st) }); err != nil || st.Nlink != 1 {
		return nil, contractError(CodeMarkerInvalid, "store marker is not a single regular file")
	}
	if check == nil {
		check = releaseverify.ValidatePrivateFile
	}
	if err := check(f); err != nil {
		return nil, contractError(CodeMarkerInvalid, "store marker is not private")
	}
	data, overflow, err := readBounded(f, maxMarkerBytes)
	if overflow || err != nil {
		return nil, contractError(CodeMarkerInvalid, "read store marker")
	}
	return data, nil
}

func IsMarkerStaging(name string) bool {
	suffix, ok := strings.CutPrefix(name, markerStagingPrefix)
	return ok && lowerHexID(suffix, 8)
}

type stagedMarker struct {
	root string
	dir  *os.File
	name string
	sync func(*os.File) error
}

func PublishStoreMarker(root string, baseline int64, check func(*os.File) error) error {
	staged, err := stageStoreMarker(root, baseline, syncFile)
	if err != nil {
		return redact(err, pathLabel{root, "the store root"})
	}
	defer staged.close()
	return redact(staged.install(baseline, check), pathLabel{root, "the store root"})
}

func syncFile(f *os.File) error { return f.Sync() }

func stageStoreMarker(root string, baseline int64, sync func(*os.File) error) (stagedMarker, error) {
	if baseline <= 0 {
		return stagedMarker{}, contractError(CodeMarkerInvalid, "store marker baseline must be positive")
	}
	dir, err := os.Open(root)
	if err != nil {
		return stagedMarker{}, fmt.Errorf("open store root: %w", err)
	}
	var suffix [8]byte
	if _, err = rand.Read(suffix[:]); err != nil {
		_ = dir.Close()
		return stagedMarker{}, fmt.Errorf("name the staged store marker: %w", err)
	}
	staged := stagedMarker{root: root, dir: dir, name: markerStagingPrefix + hex.EncodeToString(suffix[:]), sync: sync}
	f, err := openAt(dir, staged.name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0600)
	if err != nil {
		_ = dir.Close()
		return stagedMarker{}, fmt.Errorf("stage store marker: %w", err)
	}
	_, err = f.Write(markerBytes(baseline))
	if err == nil {
		err = sync(f)
	}
	if err = errors.Join(err, f.Close()); err == nil {
		err = sync(dir)
	}
	if err != nil {
		staged.close()
		return stagedMarker{}, fmt.Errorf("stage store marker: %w", err)
	}
	return staged, nil
}

func (s stagedMarker) install(baseline int64, check func(*os.File) error) error {
	err := ignoringEINTR(func() error { return renameNoReplace(int(s.dir.Fd()), s.name, StoreMarkerName) })
	if errors.Is(err, unix.EEXIST) {
		if err = s.discard(); err != nil {
			return err
		}
		existing, readErr := ReadStoreMarker(s.root, check)
		if readErr != nil {
			return readErr
		}
		if existing.Baseline != baseline {
			return contractError(CodeMarkerInvalid, "store marker names another baseline")
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("install store marker: %w", err)
	}
	if err = s.sync(s.dir); err != nil {
		return fmt.Errorf("sync store root: %w", err)
	}
	return nil
}

func (s stagedMarker) discard() error {
	err := ignoringEINTR(func() error { return unix.Unlinkat(int(s.dir.Fd()), s.name, 0) })
	if err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("remove staged store marker: %w", err)
	}
	if err = s.sync(s.dir); err != nil {
		return fmt.Errorf("sync store root: %w", err)
	}
	return nil
}

func (s stagedMarker) close() {
	if s.dir != nil {
		_ = s.discard()
		_ = s.dir.Close()
	}
}

func RemoveMarkerStaging(root string) error {
	return redact(removeMarkerStaging(root, syncFile), pathLabel{root, "the store root"})
}

func removeMarkerStaging(root string, sync func(*os.File) error) error {
	dir, err := os.Open(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open store root: %w", err)
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return fmt.Errorf("list store root: %w", err)
	}
	removed := false
	for _, name := range names {
		if !IsMarkerStaging(name) {
			continue
		}
		var st unix.Stat_t
		if err = ignoringEINTR(func() error { return unix.Fstatat(int(dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW) }); err != nil {
			return fmt.Errorf("inspect staged store marker: %w", err)
		}
		if uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG {
			return contractError(CodeMarkerInvalid, "a staged store marker is not a regular file")
		}
		if err = ignoringEINTR(func() error { return unix.Unlinkat(int(dir.Fd()), name, 0) }); err != nil && !errors.Is(err, unix.ENOENT) {
			return fmt.Errorf("remove staged store marker: %w", err)
		}
		removed = true
	}
	if removed {
		if err = sync(dir); err != nil {
			return fmt.Errorf("sync store root: %w", err)
		}
	}
	return nil
}
