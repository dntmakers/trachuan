package lawreview

import (
	"context"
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

func validTestRelease(t *testing.T) (Release, Config, string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srcPath := filepath.Join(base, "corpus.dump")
	payload := []byte("synthetic-dump-payload")
	if err = os.WriteFile(srcPath, payload, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	r := Release{
		Country:        "vn",
		Rel:            "20990101",
		ManifestSHA256: strings.Repeat("a", 64),
		DumpObject:     "vn/20990101/corpus.dump",
		DumpPath:       srcPath,
		DumpSHA256:     hex.EncodeToString(sum[:]),
		DumpSize:       int64(len(payload)),
		SchemaVersion:  9,
		Extensions:     map[string]string{"vector": "0.8.0", "ltree": "1.3"},
		Recipes: Recipes{
			Dense:     []byte(`{"version":1}`),
			Chunk:     []byte(`{"version":1}`),
			Lexical:   []byte(`{"version":1}`),
			Retrieval: []byte(`{"version":1}`),
		},
	}
	cfg := Config{
		BuilderURL:  "postgres://192.0.2.1/postgres",
		BuilderRole: "corpus_builder",
		Template:    "corpus_template",
		PgRestore:   "pg_restore",
	}
	return r, cfg, base
}

func TestFreeze_DumpFileAndTempDirPairing(t *testing.T) {
	r, cfg, base := validTestRelease(t)
	f, err := os.Open(r.DumpPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	tempRoot := filepath.Join(base, "work-tmp")
	if err = os.Mkdir(tempRoot, 0700); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(base, "link-tmp")
	if err = os.Symlink(tempRoot, linkDir); err != nil {
		t.Fatal(err)
	}
	notDir := filepath.Join(base, "not-dir")
	if err = os.WriteFile(notDir, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	t.Run("dumpfile-without-tempdir", func(t *testing.T) {
		rFile := r
		rFile.DumpFile = f
		_, freezeErr := Freeze(context.Background(), rFile, nil, cfg)
		if freezeErr == nil || !strings.Contains(freezeErr.Error(), "must be set together") {
			t.Fatalf("expected pairing error, got %v", freezeErr)
		}
	})

	t.Run("tempdir-without-dumpfile", func(t *testing.T) {
		cfgWithDir := cfg
		cfgWithDir.TempDir = tempRoot
		_, freezeErr := Freeze(context.Background(), r, nil, cfgWithDir)
		if freezeErr == nil || !strings.Contains(freezeErr.Error(), "must be set together") {
			t.Fatalf("expected pairing error, got %v", freezeErr)
		}
	})

	for _, tc := range []struct {
		name string
		dir  string
	}{
		{"relative", "work/tmp"},
		{"unclean", tempRoot + "/../work-tmp"},
		{"root", "/"},
		{"missing", filepath.Join(base, "missing")},
		{"file", notDir},
		{"symlink", linkDir},
	} {
		t.Run("invalid-tempdir-"+tc.name, func(t *testing.T) {
			rFile := r
			rFile.DumpFile = f
			cfgBad := cfg
			cfgBad.TempDir = tc.dir
			_, freezeErr := Freeze(context.Background(), rFile, nil, cfgBad)
			if freezeErr == nil || !strings.Contains(freezeErr.Error(), "temporary directory") {
				t.Fatalf("expected temporary directory error for %q, got %v", tc.dir, freezeErr)
			}
		})
	}

	t.Run("valid-pair-passes-copy-guard", func(t *testing.T) {
		rFile := r
		rFile.DumpFile = f
		cfgGood := cfg
		cfgGood.TempDir = tempRoot
		_, freezeErr := Freeze(context.Background(), rFile, nil, cfgGood)
		if freezeErr == nil || strings.Contains(freezeErr.Error(), "temporary directory") || strings.Contains(freezeErr.Error(), "copy law dump") {
			t.Fatalf("expected valid DumpFile+TempDir to pass copy and fail on builder endpoint, got %v", freezeErr)
		}
	})

	t.Run("unchanged-path-mode", func(t *testing.T) {
		_, freezeErr := Freeze(context.Background(), r, nil, cfg)
		if freezeErr == nil || strings.Contains(freezeErr.Error(), "temporary directory") || strings.Contains(freezeErr.Error(), "copy law dump") {
			t.Fatalf("expected path-based mode to pass copy and fail on builder endpoint, got %v", freezeErr)
		}
	})
}

func TestCopyVerifiedFile_UsesTempDirAndRejectsSameSizeTamper(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srcPath := filepath.Join(base, "corpus.dump")
	payload := []byte("synthetic-dump-payload")
	if err = os.WriteFile(srcPath, payload, 0600); err != nil {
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
