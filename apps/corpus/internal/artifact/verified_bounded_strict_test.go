package artifact

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestReadVerifiedMemberBoundedStrict_ValidManifest(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("selected")
	if err = os.WriteFile(filepath.Join(root, "item"), data, 0600); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	raw := []byte(digest + "  item\n")
	if err = os.WriteFile(filepath.Join(root, manifestName), raw, 0600); err != nil {
		t.Fatal(err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	listed, gotHash, got, err := ReadVerifiedMemberBoundedStrict(context.Background(), root, "item", hash, 4096, 32)
	if err != nil || !listed || gotHash != digest || string(got) != string(data) {
		t.Fatalf("listed=%v digest=%s data=%q error=%v", listed, gotHash, got, err)
	}
	listed, gotHash, err = StreamVerifiedMemberBoundedStrict(context.Background(), root, "item", hash, 4096, 32, func(r io.Reader) error { _, copyErr := io.Copy(io.Discard, r); return copyErr })
	if err != nil || !listed || gotHash != digest {
		t.Fatalf("stream listed=%v digest=%s error=%v", listed, gotHash, err)
	}
}

func TestReadVerifiedMemberBoundedStrict_RejectsInvalidUnselectedEntries(t *testing.T) {
	for _, name := range []string{"uppercase digest", "parent traversal", "noncanonical path", "absolute path", "reserved manifest"} {
		t.Run(name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			data := []byte("selected")
			if err = os.WriteFile(filepath.Join(root, "item"), data, 0600); err != nil {
				t.Fatal(err)
			}
			digest := fmt.Sprintf("%x", sha256.Sum256(data))
			other := strings.Repeat("a", 64)
			member := "other"
			switch name {
			case "uppercase digest":
				other = strings.Repeat("A", 64)
			case "parent traversal":
				member = "../outside"
			case "noncanonical path":
				member = "x/../other"
			case "absolute path":
				member = "/outside"
			case "reserved manifest":
				member = manifestName
			}
			lines := []string{digest + "  item\n", other + "  " + member + "\n"}
			sort.Strings(lines)
			raw := []byte(strings.Join(lines, ""))
			if err = os.WriteFile(filepath.Join(root, manifestName), raw, 0600); err != nil {
				t.Fatal(err)
			}
			hash := fmt.Sprintf("%x", sha256.Sum256(raw))
			if _, _, _, err = ReadVerifiedMemberBoundedStrict(context.Background(), root, "item", hash, 4096, 32); err == nil || !strings.Contains(err.Error(), "invalid manifest entry") {
				t.Fatalf("expected invalid manifest entry, got %v", err)
			}
			if _, _, _, err = ReadVerifiedMemberBounded(context.Background(), root, "item", hash, 4096, 32); err != nil {
				t.Fatalf("legacy reader changed: %v", err)
			}
		})
	}
}
