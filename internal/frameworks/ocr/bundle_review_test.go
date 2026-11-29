package ocr

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
)

func TestBundleReview_GrowingMemberIsBounded(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "ocr", "vision", key, "images"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	original := files["images/1.jpg"]
	ref := fileReference{SHA256: hashLine(original), Size: int64(len(original))}
	read := 0
	err = verifyBundleMember(dir, "1.jpg", ref, maxPageBytes, func(r io.Reader) error {
		f, e := os.OpenFile(filepath.Join(work, "ocr", "vision", key, "images", "1.jpg"), os.O_APPEND|os.O_WRONLY, 0)
		if e != nil {
			return e
		}
		_, e = f.Write([]byte(strings.Repeat("x", 100)))
		_ = f.Close()
		if e != nil {
			return e
		}
		b, e := io.ReadAll(r)
		read = len(b)
		return e
	})
	if err == nil || read > len(original)+1 {
		t.Fatalf("read %d bytes, error %v", read, err)
	}
}

func TestBundleReview_UnsafeStageDoesNotDeleteChildren(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	parent := filepath.Join(work, "ocr", "vision")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(parent, ".bundle-"+strings.Repeat("a", 32))
	if err := os.Mkdir(stage, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(stage, "recipe.json")
	if err := os.WriteFile(file, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.publishBundle("vision", strings.Repeat("e", 64), files); err == nil {
		t.Fatal("accepted unsafe stage")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("removed stage child: %v", err)
	}
}

func TestBundleReview_PageTextLimit(t *testing.T) {
	_, work, v, _ := testBundleStore(t)
	text := strings.Repeat("x", 1_000_001)
	row := bundlePage{Page: 1, Text: text, ImageSHA256: v.Images[0].SHA256}
	if _, _, err := encodeBundlePages([]bundlePage{row}); err == nil {
		t.Error("encoded oversized page")
	}
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = decodeBundlePages(append(raw, '\n')); err == nil {
		t.Error("decoded oversized page")
	}
	attempt := ledgerRecord{ID: strings.Repeat("a", 32), Bundle: strings.Repeat("b", 64), Page: 1, Image: v.Images[0].SHA256}
	if err = savePage(nil, attempt, text, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Error("saved oversized page")
	}
	data, err := json.Marshal(pageReading{Bundle: attempt.Bundle, Page: 1, Image: attempt.Image, Attempt: attempt.ID, Text: text})
	if err != nil {
		t.Fatal(err)
	}
	pages := filepath.Join(work, "ocr", "pages")
	if err = os.Mkdir(pages, 0700); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	digest := hashLine(data)
	if err = os.WriteFile(filepath.Join(pages, digest+".json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readPage(work, digest, attempt); err == nil {
		t.Error("read oversized page")
	}
}

func TestBundleReview_EmptyTargetsStayIntact(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	id := strings.Repeat("f", 32)
	parent := filepath.Join(work, "ocr", "vision")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(parent, key)
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	beforeTarget, statErr := os.Stat(target)
	if statErr != nil {
		t.Fatal(statErr)
	}
	publishErr := s.publishBundle("vision", key, files)
	if publishErr == nil {
		t.Fatal("replaced empty target")
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 1 || entries[0].Name() != key {
		t.Fatalf("publication changed target or left stage: %v %v; publish: %v", entries, err, publishErr)
	}
	afterTarget, statErr := os.Stat(target)
	if statErr != nil || !os.SameFile(beforeTarget, afterTarget) {
		t.Fatal("publication changed empty target inode")
	}
	if err = os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err = s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	retired := filepath.Join(work, "ocr", "retired")
	if err = os.Mkdir(retired, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(retired, id), 0700); err != nil {
		t.Fatal(err)
	}
	retiredBefore, statErr := os.Stat(filepath.Join(retired, id))
	if statErr != nil {
		t.Fatal(statErr)
	}
	if err = s.retireBundle("vision", key, id); err == nil {
		t.Fatal("replaced empty retirement target")
	}
	retiredAfter, statErr := os.Stat(filepath.Join(retired, id))
	if statErr != nil || !os.SameFile(retiredBefore, retiredAfter) {
		t.Fatal("retirement changed empty target inode")
	}
	if _, err = os.Stat(filepath.Join(parent, key, "manifest.json")); err != nil {
		t.Fatal(err)
	}
}

func TestBundleReview_PublicationFlushesVolume(t *testing.T) {
	s, _, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	id := strings.Repeat("f", 32)
	original := syncFile
	defer func() { syncFile = original }()
	ledgerFlushes := 0
	syncFile = func(f *os.File) error {
		if f == s.ledger.file {
			ledgerFlushes++
		}
		return original(f)
	}
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	if ledgerFlushes == 0 {
		t.Fatal("publication did not flush volume after rename")
	}
	ledgerFlushes = 0
	if err := s.retireBundle("vision", key, id); err != nil {
		t.Fatal(err)
	}
	if ledgerFlushes == 0 {
		t.Fatal("retirement did not flush volume after rename")
	}
}

func TestBundleReview_UnsafeImageStagePreservesTree(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	parent := filepath.Join(work, "ocr", "vision")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(parent, ".bundle-"+strings.Repeat("a", 32))
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	recipe := filepath.Join(stage, "recipe.json")
	if err := os.WriteFile(recipe, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(stage, "images"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := s.publishBundle("vision", strings.Repeat("e", 64), files); err == nil {
		t.Fatal("accepted unsafe images directory")
	}
	if _, err := os.Stat(recipe); err != nil {
		t.Fatal("removed sibling before validating tree")
	}
}

func TestBundleReview_SealedInputDigest(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(work, "ocr", "vision", key)
	if err := os.Remove(filepath.Join(path, "recipe.json")); err != nil {
		t.Fatal(err)
	}
	input, err := readCheckerInput(path, false)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := pageSetHash([]Page{{Image: files["images/1.jpg"], Text: "synthetic"}})
	if err != nil {
		t.Fatal(err)
	}
	if input.InputSHA256 != hex.EncodeToString(expected[:]) {
		t.Fatal("sealed input digest mismatch")
	}
}

func TestBundleReview_RejectsOtherDeviceBeforePublication(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	parent := filepath.Join(work, "ocr", "vision")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(parent)
	if err != nil {
		t.Fatal(err)
	}
	original := statBundleDevice
	s.bundleDevice = func(f *os.File) (uint64, error) {
		dev, e := original(f)
		if e != nil {
			return 0, e
		}
		st, e := f.Stat()
		if e == nil && os.SameFile(st, want) {
			return dev + 1, nil
		}
		return dev, e
	}
	if err = s.publishBundle("vision", strings.Repeat("e", 64), files); err == nil {
		t.Fatal("accepted different publication device")
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatalf("changed other device: %v %v", entries, err)
	}
}

func TestBundleReview_RejectsOtherDeviceBeforeRetirement(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	id := strings.Repeat("f", 32)
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	retired := filepath.Join(work, "ocr", "retired")
	if err := os.Mkdir(retired, 0700); err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(retired)
	if err != nil {
		t.Fatal(err)
	}
	original := statBundleDevice
	s.bundleDevice = func(f *os.File) (uint64, error) {
		dev, e := original(f)
		if e != nil {
			return 0, e
		}
		st, e := f.Stat()
		if e == nil && os.SameFile(st, want) {
			return dev + 1, nil
		}
		return dev, e
	}
	if err = s.retireBundle("vision", key, id); err == nil {
		t.Fatal("accepted different retirement device")
	}
	if _, err = os.Stat(filepath.Join(work, "ocr", "vision", key, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(retired)
	if err != nil || len(entries) != 0 {
		t.Fatalf("changed retirement target: %v %v", entries, err)
	}
}

func TestBundleReview_DirectoryListingStopsAtLimit(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dirPath := filepath.Join(root, "entries")
	if err = os.Mkdir(dirPath, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if err = os.WriteFile(filepath.Join(dirPath, strconv.Itoa(i)), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := releaseverify.OpenPrivateDirectory(dirPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	if err = bundleEntries(dir, map[string]bool{"0": true}); err == nil {
		t.Fatal("accepted extra entries")
	}
	names, err := dir.Readdirnames(1)
	if err != nil || len(names) != 1 {
		t.Fatalf("directory scan exhausted: %v %v", names, err)
	}
}

func TestBundleReview_ChangedStageEntryIsRefused(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(root, "stage")
	if err = os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(stage, "recipe.json")
	if err = os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	dir, err := releaseverify.OpenPrivateDirectory(stage)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dir.Close() }()
	entries, _, err := inspectStageFiles(dir, false)
	if err != nil || len(entries) != 1 {
		t.Fatalf("inspect stage: %v", err)
	}
	defer func() { _ = entries[0].file.Close() }()
	if err = os.Rename(path, filepath.Join(stage, "old")); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = stageFileIdentity(dir, entries[0]); err == nil {
		t.Fatal("accepted substituted inode")
	}
}

func TestBundleReview_RejectsOtherDeviceStage(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	parent := filepath.Join(work, "ocr", "vision")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	mismatched := false
	s.bundleDevice = func(f *os.File) (uint64, error) {
		dev, err := statBundleDevice(f)
		if err != nil || mismatched {
			return dev, err
		}
		st, err := f.Stat()
		if err != nil {
			return 0, err
		}
		names, err := os.ReadDir(parent)
		if err != nil {
			return 0, err
		}
		for _, name := range names {
			if !bundleStageName(name.Name()) {
				continue
			}
			candidate, e := os.Stat(filepath.Join(parent, name.Name()))
			if e == nil && os.SameFile(candidate, st) {
				mismatched = true
				return dev + 1, nil
			}
		}
		return dev, nil
	}
	if err := s.publishBundle("vision", strings.Repeat("e", 64), files); err == nil || !mismatched {
		t.Fatal("accepted stage on another device")
	}
	names, err := os.ReadDir(parent)
	if err != nil || len(names) != 0 {
		t.Fatalf("changed publication state: %v %v", names, err)
	}
}
