package artifact

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	stdhash "hash"
	"io"
	"os"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

func VerifyCapsule(ctx context.Context, dir, artifactSHA256 string, memberSHA256 map[string]string, consume func(string, io.Reader) error) (err error) {
	limits := map[string]int64{"report.json": 16 << 20, "manifest.json": 1 << 20, "manifest.sigstore.json": 2 << 20, "findings.json": 16 << 20, "identity.jsonl": 1 << 30}
	if consume == nil || (len(memberSHA256) != 3 && len(memberSHA256) != 5) {
		return fmt.Errorf("invalid capsule members")
	}
	for _, name := range []string{"report.json", "manifest.json", "manifest.sigstore.json"} {
		if _, ok := memberSHA256[name]; !ok {
			return fmt.Errorf("missing capsule pin %s", name)
		}
	}
	for name, digest := range memberSHA256 {
		if _, ok := limits[name]; !ok || !capsuleDigest(digest) {
			return fmt.Errorf("invalid capsule pin %s", name)
		}
	}
	if _, a := memberSHA256["findings.json"]; a {
		if _, b := memberSHA256["identity.jsonl"]; !b {
			return fmt.Errorf("missing identity pin")
		}
	} else if _, b := memberSHA256["identity.jsonl"]; b {
		return fmt.Errorf("missing findings pin")
	}
	if !capsuleDigest(artifactSHA256) {
		return fmt.Errorf("invalid capsule manifest pin")
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("verify capsule: %w", err)
	}
	fd, err := capsuleOpenDir(ctx, dir)
	if err != nil {
		return fmt.Errorf("open capsule directory: %w", err)
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	var manifest bytes.Buffer
	if err = capsuleRead(ctx, fd, manifestName, 1024, artifactSHA256, func(r io.Reader) error { _, e := io.Copy(&manifest, r); return e }); err != nil {
		return err
	}
	names := make([]string, 0, len(memberSHA256))
	for name := range memberSHA256 {
		names = append(names, name)
	}
	sort.Strings(names)
	lines := make([]string, 0, len(names))
	for _, name := range names {
		lines = append(lines, fmt.Sprintf("%s  %s\n", memberSHA256[name], name))
	}
	sort.Strings(lines)
	if manifest.String() != strings.Join(lines, "") {
		return fmt.Errorf("capsule manifest members mismatch")
	}
	for _, name := range names {
		if err = capsuleRead(ctx, fd, name, limits[name], memberSHA256[name], func(r io.Reader) error { return consume(name, r) }); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("verify capsule: %w", err)
	}
	return nil
}

func capsuleOpenDir(ctx context.Context, path string) (int, error) {
	if path == "" {
		return -1, fmt.Errorf("empty capsule directory")
	}
	root := "."
	if strings.HasPrefix(path, "/") {
		root = "/"
	}
	flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Open(root, flags, 0)
	if err != nil {
		return -1, err
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return -1, errors.Join(fmt.Errorf("parent component in capsule path"), unix.Close(fd))
		}
		if err := ctx.Err(); err != nil {
			return -1, errors.Join(err, unix.Close(fd))
		}
		next, openErr := unix.Openat(fd, part, flags, 0)
		closeErr := unix.Close(fd)
		if openErr != nil {
			return -1, errors.Join(openErr, closeErr)
		}
		if closeErr != nil {
			return -1, errors.Join(closeErr, unix.Close(next))
		}
		fd = next
	}
	return fd, nil
}

func capsuleDigest(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

type capsuleReader struct {
	ctx   context.Context
	r     io.Reader
	hash  stdhash.Hash
	count int64
	err   error
}

func (r *capsuleReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		r.err = err
		return 0, err
	}
	n, err := r.r.Read(p)
	if n > 0 {
		_, _ = r.hash.Write(p[:n])
		r.count += int64(n)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}

func capsuleRead(ctx context.Context, dirfd int, name string, limit int64, digest string, consume func(io.Reader) error) (err error) {
	fd, err := unix.Openat(dirfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("open capsule member %s: %w", name, err)
	}
	f := os.NewFile(uintptr(fd), name)
	defer func() { err = errors.Join(err, f.Close()) }()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return fmt.Errorf("stat capsule member %s: %w", name, err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG {
		return fmt.Errorf("capsule member %s is not regular", name)
	}
	r := &capsuleReader{ctx: ctx, r: io.LimitReader(f, limit+1), hash: sha256.New()}
	if err = consume(r); err != nil {
		return fmt.Errorf("consume capsule member %s: %w", name, err)
	}
	if r.err != nil {
		return fmt.Errorf("read capsule member %s: %w", name, r.err)
	}
	var probe [1]byte
	n, readErr := r.Read(probe[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return fmt.Errorf("read capsule member %s: %w", name, readErr)
	}
	if r.count > limit {
		return fmt.Errorf("capsule member %s exceeds limit", name)
	}
	if n != 0 || readErr != io.EOF {
		return fmt.Errorf("capsule member %s was not fully consumed", name)
	}
	if hex.EncodeToString(r.hash.Sum(nil)) != digest {
		return fmt.Errorf("capsule member %s digest mismatch", name)
	}
	return nil
}
