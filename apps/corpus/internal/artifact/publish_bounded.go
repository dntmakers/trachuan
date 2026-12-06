package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func (s Store) PublishBoundedValidated(ctx context.Context, stage, inputHash, recipeHash string, maxManifestBytes int64, memberLimits map[string]int64, write func(string) error, validate func(string, string) error) (result Result, err error) {
	if ctx == nil || write == nil || validate == nil || maxManifestBytes < 0 || maxManifestBytes == math.MaxInt64 || len(memberLimits) == 0 {
		return Result{}, fmt.Errorf("invalid bounded publication input")
	}
	if err = validKey(stage, inputHash, recipeHash); err != nil {
		return Result{}, err
	}
	for name, limit := range memberLimits {
		if limit < 0 || limit == math.MaxInt64 || !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." || name == manifestName || strings.ContainsAny(name, "\n\r") {
			return Result{}, fmt.Errorf("invalid artifact member or limit %q", name)
		}
	}
	if err = ctx.Err(); err != nil {
		return Result{}, err
	}
	for _, dir := range []string{filepath.Join(s.Root, ".tmp"), filepath.Join(s.Root, ".locks"), filepath.Join(s.Root, stage)} {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return Result{}, fmt.Errorf("create artifact directory: %w", err)
		}
	}
	if err = syncPath(s.Root, s.sync); err != nil {
		return Result{}, fmt.Errorf("sync artifact root: %w", err)
	}
	temp, err := os.MkdirTemp(filepath.Join(s.Root, ".tmp"), "artifact-")
	if err != nil {
		return Result{}, fmt.Errorf("create temporary artifact: %w", err)
	}
	defer func() {
		if cleanupErr := os.RemoveAll(temp); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove temporary artifact: %w", cleanupErr))
			result = Result{}
		}
	}()
	if err = write(temp); err != nil {
		return Result{}, fmt.Errorf("write artifact: %w", err)
	}
	if _, err = os.Lstat(filepath.Join(temp, manifestName)); err == nil {
		return Result{}, fmt.Errorf("writer created reserved manifest")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("inspect manifest: %w", err)
	}
	manifestBytes, err := boundedCandidateManifest(ctx, temp, maxManifestBytes, memberLimits)
	if err != nil {
		return Result{}, err
	}
	if err = os.WriteFile(filepath.Join(temp, manifestName), manifestBytes, 0600); err != nil {
		return Result{}, fmt.Errorf("write manifest: %w", err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(manifestBytes))
	if err = boundedExactArtifact(ctx, temp, sum, maxManifestBytes, memberLimits); err != nil {
		return Result{}, fmt.Errorf("verify staged artifact: %w", err)
	}
	if err = syncBoundedCandidate(ctx, temp, memberLimits, s.sync); err != nil {
		return Result{}, fmt.Errorf("sync artifact: %w", err)
	}
	key := stage + "-" + inputHash + "-" + recipeHash
	f, err := lock(ctx, filepath.Join(s.Root, ".locks", key+".lock"))
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = f.Close() }()
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()
	if err = boundedExactArtifact(ctx, temp, sum, maxManifestBytes, memberLimits); err != nil {
		return Result{}, fmt.Errorf("recheck staged artifact: %w", err)
	}
	if err = validate(temp, sum); err != nil {
		return Result{}, fmt.Errorf("validate staged artifact: %w", err)
	}
	if err = boundedExactArtifact(ctx, temp, sum, maxManifestBytes, memberLimits); err != nil {
		return Result{}, fmt.Errorf("recheck validated staged artifact: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return Result{}, err
	}
	rel := filepath.Join(stage, inputHash+"-"+recipeHash)
	path := s.Abs(rel)
	_, err = os.Lstat(path)
	if err == nil {
		winner, readErr := boundedArtifactHash(ctx, path, maxManifestBytes)
		if readErr != nil {
			return Result{}, fmt.Errorf("read existing artifact: %w", readErr)
		}
		if err = boundedExactArtifact(ctx, path, winner, maxManifestBytes, memberLimits); err != nil {
			return Result{}, fmt.Errorf("verify existing artifact: %w", err)
		}
		if err = validate(path, winner); err != nil {
			return Result{}, fmt.Errorf("validate existing artifact: %w", err)
		}
		if err = boundedExactArtifact(ctx, path, winner, maxManifestBytes, memberLimits); err != nil {
			return Result{}, fmt.Errorf("recheck validated existing artifact: %w", err)
		}
		if err = ctx.Err(); err != nil {
			return Result{}, err
		}
		if err = syncPath(filepath.Dir(path), s.sync); err != nil {
			return Result{}, fmt.Errorf("sync artifact parent: %w", err)
		}
		return Result{Path: rel, SHA256: winner, InputHash: inputHash, Adopted: true}, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("inspect artifact: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return Result{}, err
	}
	if err = os.Rename(temp, path); err != nil {
		return Result{}, fmt.Errorf("publish artifact: %w", err)
	}
	if err = syncPath(filepath.Dir(path), s.sync); err != nil {
		return Result{}, fmt.Errorf("sync artifact parent: %w", err)
	}
	return Result{Path: rel, SHA256: sum, InputHash: inputHash}, nil
}

func syncBoundedCandidate(ctx context.Context, dir string, limits map[string]int64, syncFn func(string) error) error {
	dirs := map[string]struct{}{dir: {}}
	files := []string{manifestName}
	for name := range limits {
		files = append(files, name)
		for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
			dirs[filepath.Join(dir, parent)] = struct{}{}
		}
	}
	sort.Strings(files)
	for _, name := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := syncPath(filepath.Join(dir, name), syncFn); err != nil {
			return err
		}
	}
	parents := make([]string, 0, len(dirs))
	for path := range dirs {
		parents = append(parents, path)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(parents)))
	for _, path := range parents {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := syncPath(path, syncFn); err != nil {
			return err
		}
	}
	return nil
}

func boundedCandidateManifest(ctx context.Context, dir string, manifestLimit int64, limits map[string]int64) ([]byte, error) {
	remaining := manifestLimit
	for name := range limits {
		length := int64(len(filepath.ToSlash(name))) + 67
		if length > remaining {
			return nil, fmt.Errorf("candidate manifest exceeds limit")
		}
		remaining -= length
	}
	var lines []string
	for name, limit := range limits {
		digest, err := boundedCandidateHash(ctx, dir, name, limit)
		if err != nil {
			return nil, fmt.Errorf("hash candidate member %s: %w", name, err)
		}
		lines = append(lines, digest+"  "+filepath.ToSlash(name)+"\n")
	}
	sort.Strings(lines)
	data := []byte(strings.Join(lines, ""))
	if int64(len(data)) > manifestLimit {
		return nil, fmt.Errorf("candidate manifest exceeds limit")
	}
	return data, nil
}

func boundedCandidateHash(ctx context.Context, dir, name string, limit int64) (digest string, err error) {
	parent, err := capsuleOpenDir(ctx, filepath.Join(dir, filepath.Dir(name)))
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, unix.Close(parent)) }()
	fd, err := unix.Openat(parent, filepath.Base(name), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(fd), name)
	defer func() { err = errors.Join(err, f.Close()) }()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return "", err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Size < 0 || stat.Size > limit {
		return "", fmt.Errorf("invalid member type or size")
	}
	h := sha256.New()
	count, err := io.Copy(h, &boundedContextReader{ctx: ctx, r: io.LimitReader(f, stat.Size+1)})
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if count != stat.Size {
		return "", fmt.Errorf("candidate member extent changed")
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func boundedArtifactHash(ctx context.Context, dir string, limit int64) (string, error) {
	fd, err := capsuleOpenDir(ctx, dir)
	if err != nil {
		return "", err
	}
	data, readErr := readBoundedDescriptor(ctx, fd, manifestName, limit)
	if closeErr := unix.Close(fd); readErr != nil || closeErr != nil {
		return "", errors.Join(readErr, closeErr)
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func boundedExactArtifact(ctx context.Context, dir, hash string, manifestLimit int64, limits map[string]int64) error {
	fd, err := capsuleOpenDir(ctx, dir)
	if err != nil {
		return err
	}
	entries, readErr := readBoundedManifest(ctx, fd, hash, manifestLimit, true)
	if closeErr := unix.Close(fd); readErr != nil || closeErr != nil {
		return errors.Join(readErr, closeErr)
	}
	if len(entries) != len(limits) {
		return fmt.Errorf("artifact member set differs")
	}
	for name := range limits {
		if _, ok := entries[filepath.ToSlash(name)]; !ok {
			return fmt.Errorf("missing artifact member %s", name)
		}
	}
	return VerifyArtifactBounded(ctx, dir, hash, manifestLimit, limits)
}
