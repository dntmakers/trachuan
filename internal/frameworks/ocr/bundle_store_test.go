package ocr

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testBundleStore(t *testing.T) (*ledgerSequence, string, visionManifest, map[string][]byte) {
	t.Helper()
	managed, work := testOCRRoots(t)
	if initErr := initializeLedger(managed, work, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); initErr != nil {
		t.Fatal(initErr)
	}
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	s, err := l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	image := []byte("synthetic jpeg")
	pages, _, err := encodeBundlePages([]bundlePage{{Page: 1, Text: "synthetic", ImageSHA256: hashLine(image)}})
	if err != nil {
		t.Fatal(err)
	}
	recipe := []byte("synthetic recipe")
	ref := func(b []byte) fileReference { return fileReference{SHA256: hashLine(b), Size: int64(len(b))} }
	manifest := visionManifest{SchemaVersion: 1, Code: "example", Version: "1", PDFSHA256: strings.Repeat("a", 64), Recipe: ref(recipe), TermsID: "terms", TermsSHA256: strings.Repeat("b", 64), Ledger: ledgerPrefix{LedgerID: strings.Repeat("c", 32), SHA256: strings.Repeat("d", 64)}, Pages: ref(pages), Images: []fileReference{ref(image)}}
	data, _, err := encodeVisionManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return s, work, manifest, map[string][]byte{"manifest.json": data, "recipe.json": recipe, "pages.jsonl": pages, "images/1.jpg": image}
}

func TestBundleStore_RoundTripAndExclusive(t *testing.T) {
	t.Parallel()
	s, _, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	got, err := readBundle(s.ledger.work, "vision", key)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Manifest, files["manifest.json"]) || len(got.Pages) != 1 || got.Pages[0].Text != "synthetic" {
		t.Fatal("bundle differs")
	}
	if err := s.publishBundle("vision", key, files); err == nil {
		t.Fatal("replaced existing bundle")
	}
	id := strings.Repeat("f", 32)
	if err := s.retireBundle("vision", key, id); err != nil {
		t.Fatal(err)
	}
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	if err := s.retireBundle("vision", key, id); err == nil {
		t.Fatal("replaced retired bundle")
	}
}

func TestBundleStore_RejectsDamage(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"link", "extra", "missing", "mode", "size", "hash", "page"} {
		t.Run(name, func(t *testing.T) {
			s, work, _, files := testBundleStore(t)
			key := strings.Repeat("e", 64)
			if err := s.publishBundle("vision", key, files); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(work, "ocr", "vision", key)
			image := filepath.Join(dir, "images", "1.jpg")
			switch name {
			case "link":
				if err := os.Remove(image); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(dir, "recipe.json"), image); err != nil {
					t.Fatal(err)
				}
			case "extra":
				if err := os.WriteFile(filepath.Join(dir, "extra"), []byte("x"), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing":
				if err := os.Remove(image); err != nil {
					t.Fatal(err)
				}
			case "mode":
				if err := os.Chmod(image, 0644); err != nil {
					t.Fatal(err)
				}
			case "size":
				if err := os.WriteFile(image, []byte("x"), 0600); err != nil {
					t.Fatal(err)
				}
			case "hash":
				if err := os.WriteFile(image, bytes.Repeat([]byte("x"), len(files["images/1.jpg"])), 0600); err != nil {
					t.Fatal(err)
				}
			case "page":
				if err := os.RemoveAll(filepath.Join(dir, "images")); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := readBundle(work, "vision", key); err == nil {
				t.Fatal("accepted damaged bundle")
			}
		})
	}
}

func TestBundleStore_CheckRoundTrip(t *testing.T) {
	s, work, v, _ := testBundleStore(t)
	recipe, evidence := []byte("checker recipe"), []byte("synthetic evidence")
	ref := func(b []byte) fileReference { return fileReference{SHA256: hashLine(b), Size: int64(len(b))} }
	manifest := checkManifest{SchemaVersion: 1, Code: v.Code, Version: v.Version, PDFSHA256: v.PDFSHA256, VisionManifestSHA256: strings.Repeat("e", 64), Recipe: ref(recipe), TermsID: v.TermsID, TermsSHA256: v.TermsSHA256, Ledger: v.Ledger, Evidence: ref(evidence)}
	data, _, err := encodeCheckManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"manifest.json": data, "recipe.json": recipe, "check.json": evidence}
	key := strings.Repeat("d", 64)
	if publishErr := s.publishBundle("check", key, files); publishErr != nil {
		t.Fatal(publishErr)
	}
	got, err := readBundle(work, "check", key)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Manifest, files["manifest.json"]) {
		t.Fatal("bundle differs")
	}
}

func TestBundleStore_FailureBeforeRenameLeavesNoLiveBundle(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	delete(files, "pages.jsonl")
	key := strings.Repeat("e", 64)
	if err := s.publishBundle("vision", key, files); err == nil {
		t.Fatal("accepted incomplete bundle")
	}
	if _, err := os.Lstat(filepath.Join(work, "ocr", "vision", key)); !os.IsNotExist(err) {
		t.Fatalf("live bundle exists: %v", err)
	}
}

func TestBundleStore_RejectsPageImageMismatch(t *testing.T) {
	s, work, manifest, files := testBundleStore(t)
	pages, _, err := encodeBundlePages([]bundlePage{{Page: 1, Text: "synthetic", ImageSHA256: strings.Repeat("a", 64)}})
	if err != nil {
		t.Fatal(err)
	}
	manifest.Pages = fileReference{SHA256: hashLine(pages), Size: int64(len(pages))}
	data, _, err := encodeVisionManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	files["manifest.json"], files["pages.jsonl"] = data, pages
	key := strings.Repeat("e", 64)
	if err = s.publishBundle("vision", key, files); err == nil {
		t.Fatal("accepted mismatched page")
	}
	if _, err = os.Lstat(filepath.Join(work, "ocr", "vision", key)); !os.IsNotExist(err) {
		t.Fatalf("published mismatched page: %v", err)
	}
}

func TestBundleStore_RemovesStages(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	broken := map[string][]byte{"manifest.json": files["manifest.json"]}
	if err := s.publishBundle("vision", key, broken); err == nil {
		t.Fatal("accepted incomplete bundle")
	}
	parent := filepath.Join(work, "ocr", "vision")
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed stage remains: %v %v", entries, err)
	}
	stale := filepath.Join(parent, ".bundle-"+strings.Repeat("a", 32))
	if err = os.Mkdir(stale, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(stale, "recipe.json"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale stage remains: %v", err)
	}
}

func TestPageTextBound(t *testing.T) {
	text := strings.Repeat("x", 1_000_001)
	tree, err := parseProviderJSON([]byte(`{"responses":[{"fullTextAnnotation":{"text":"`+text+`"}}]}`), visionProvider)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = visionText(tree); err == nil {
		t.Fatal("accepted oversized Vision text")
	}
	if _, err = pageSetHash([]Page{{Image: []byte("synthetic"), Text: text}}); err == nil {
		t.Fatal("accepted oversized checker page")
	}
}

func testOCRRoots(t *testing.T) (string, string) {
	t.Helper()
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	for _, path := range []string{managed, work} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return managed, work
}
