package lawreview

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
)

func TestAnchorTree_ResolveAndSuffix(t *testing.T) {
	parent := int64(1)
	doc := Document{
		Present: true,
		Nodes: []retrieval.Provision{
			{ID: 1, Identity: retrieval.Identity{Anchor: "dieu-5"}, Heading: "First", Text: "Lead"},
			{ID: 2, ParentID: &parent, Identity: retrieval.Identity{Anchor: "dieu-5/khoan-2"}, Text: "Clause"},
			{ID: 3, Identity: retrieval.Identity{Anchor: "dieu-5~2"}, Text: "Dup"},
		},
	}
	tree := NewAnchorTree(doc)
	target, err := tree.Resolve("dieu-5/khoan-2")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !target.Present || target.AnchorAmbiguous || len(target.Ancestors) != 1 || !target.Ancestors[0].Ambiguous || !target.AnyAnchorAmbiguous() {
		t.Fatalf("unexpected resolved target: %+v", target)
	}
	if !AnchorHasSuffix("dieu-5~2") || AnchorHasSuffix("dieu-5") || AnchorHasSuffix("dieu-5~2/khoan-1") {
		t.Fatal("unexpected AnchorHasSuffix decision")
	}
}

func TestCopyVerifiedFile_UsesTempDirAndRejectsSameSizeTamper(t *testing.T) {
	base := t.TempDir()
	srcPath := filepath.Join(base, "corpus.dump")
	payload := []byte("synthetic-dump-payload")
	if err := os.WriteFile(srcPath, payload, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])

	f, err := os.Open(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	tempRoot := filepath.Join(base, "work-tmp")
	if err = os.Mkdir(tempRoot, 0700); err != nil {
		t.Fatal(err)
	}
	copied, cleanup, err := copyVerifiedFile(tempRoot, f, digest, int64(len(payload)))
	if err != nil {
		t.Fatalf("copyVerifiedFile: %v", err)
	}
	if !strings.HasPrefix(copied, tempRoot+string(filepath.Separator)) {
		cleanup()
		t.Fatalf("copied file %q outside temp root %q", copied, tempRoot)
	}
	cleanup()
	if _, statErr := os.Stat(copied); !os.IsNotExist(statErr) {
		t.Fatal("staged dump was not cleaned up")
	}

	mutated := append([]byte(nil), payload...)
	mutated[0] ^= 0xff
	if err = os.WriteFile(srcPath, mutated, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = copyVerifiedFile(tempRoot, f, digest, int64(len(payload))); err == nil {
		t.Fatal("accepted same-size mutated dump")
	}
}
