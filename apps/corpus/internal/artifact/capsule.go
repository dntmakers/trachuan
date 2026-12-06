package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

var capsuleLimits = map[string]int64{"report.json": 16 << 20, "manifest.json": 1 << 20, "manifest.sigstore.json": 2 << 20, "findings.json": 16 << 20, "identity.jsonl": 1 << 30}

func VerifyCapsule(ctx context.Context, dir, artifactSHA256 string, memberSHA256 map[string]string, consume func(string, io.Reader) error) (err error) {
	if ctx == nil || consume == nil || (len(memberSHA256) != 3 && len(memberSHA256) != 5) {
		return fmt.Errorf("invalid capsule members")
	}
	for _, name := range []string{"report.json", "manifest.json", "manifest.sigstore.json"} {
		if _, ok := memberSHA256[name]; !ok {
			return fmt.Errorf("missing capsule pin %s", name)
		}
	}
	for name, digest := range memberSHA256 {
		if _, ok := capsuleLimits[name]; !ok || !capsuleDigest(digest) {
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
	fd, err := extentOpenDir(ctx, dir)
	if err != nil {
		return fmt.Errorf("open capsule directory: %w", err)
	}
	defer func() { err = errors.Join(err, unix.Close(fd)) }()
	manifest, err := extentReadManifest(ctx, fd, 1024)
	if err != nil {
		return fmt.Errorf("read capsule manifest: %w", err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(manifest)) != artifactSHA256 {
		return ErrManifestHashMismatch
	}
	names := make([]string, 0, len(memberSHA256))
	for name := range memberSHA256 {
		names = append(names, name)
	}
	sort.Strings(names)
	lines := make([]string, 0, len(names))
	for _, name := range names {
		lines = append(lines, memberSHA256[name]+"  "+name+"\n")
	}
	sort.Strings(lines)
	if string(manifest) != strings.Join(lines, "") {
		return fmt.Errorf("capsule manifest members mismatch")
	}
	for _, name := range names {
		read := requireFullConsumption(func(r io.Reader) error { return consume(name, r) })
		if err = extentReadMember(ctx, fd, name, memberSHA256[name], capsuleLimits[name], read); err != nil {
			return fmt.Errorf("verify capsule member %s: %w", name, err)
		}
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("verify capsule: %w", err)
	}
	return nil
}
