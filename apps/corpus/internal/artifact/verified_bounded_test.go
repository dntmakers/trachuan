package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestReadVerifiedMemberBounded(t *testing.T) {
	dir := extentTempDir(t)
	data := []byte("hello")
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	manifest := []byte(fmt.Sprintf("%s  member\n", digest))
	hash := fmt.Sprintf("%x", sha256.Sum256(manifest))
	if err := os.WriteFile(filepath.Join(dir, manifestName), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "member"), data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, member, hash     string
		manifestCap, memberCap int64
		listed                 bool
		wantErr                bool
	}{
		{"exact", "member", hash, int64(len(manifest)), int64(len(data)), true, false},
		{"manifest overflow", "member", hash, int64(len(manifest) - 1), 100, false, true},
		{"absent manifest overflow", "missing", hash, int64(len(manifest) - 1), 100, false, true},
		{"member overflow", "member", hash, int64(len(manifest)), int64(len(data) - 1), false, true},
		{"manifest digest", "member", "bad", int64(len(manifest)), 100, false, true},
		{"absent", "missing", hash, int64(len(manifest)), 100, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listed, gotDigest, got, err := ReadVerifiedMemberBounded(context.Background(), dir, tc.member, tc.hash, tc.manifestCap, tc.memberCap)
			if (err != nil) != tc.wantErr || listed != tc.listed {
				t.Fatalf("listed=%v error=%v", listed, err)
			}
			if listed && (gotDigest != digest || string(got) != string(data)) {
				t.Fatalf("digest=%q data=%q", gotDigest, got)
			}
		})
	}
	if err := os.WriteFile(filepath.Join(dir, "unlisted"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadVerifiedMemberBounded(context.Background(), dir, "unlisted", hash, int64(len(manifest)), 100); !errors.Is(err, ErrUnlistedMember) {
		t.Fatalf("unlisted error = %v", err)
	}
	if _, _, _, err := ReadVerifiedMemberBounded(context.Background(), dir, "member", "bad", int64(len(manifest)), 100); !errors.Is(err, ErrManifestHashMismatch) {
		t.Fatalf("manifest error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "member"), []byte("wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadVerifiedMemberBounded(context.Background(), dir, "member", hash, int64(len(manifest)), 100); err == nil {
		t.Fatal("accepted altered member")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, err := ReadVerifiedMemberBounded(ctx, dir, "missing", hash, int64(len(manifest)), 100); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error = %v", err)
	}
}
