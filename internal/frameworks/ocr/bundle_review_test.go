package ocr

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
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
	requireOCRFS(t)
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
	requireOCRFS(t)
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

func TestBundleReview_ReplacedStageNotRemoved(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	parent := filepath.Join(work, "ocr", "vision")
	key := strings.Repeat("e", 64)
	original := renamePublished
	defer func() { renamePublished = original }()
	var replaced string
	renamePublished = func(fd int, from, to string, replace bool) error {
		replaced = filepath.Join(parent, from)
		if err := os.Rename(replaced, replaced+"-saved"); err != nil {
			return err
		}
		if err := os.Mkdir(replaced, 0700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(replaced, "recipe.json"), []byte("replacement"), 0600); err != nil {
			return err
		}
		return errors.New("synthetic interruption")
	}
	if err := s.publishBundle("vision", key, files); err == nil {
		t.Fatal("accepted interrupted publication")
	}
	if data, err := os.ReadFile(filepath.Join(replaced, "recipe.json")); err != nil || string(data) != "replacement" {
		t.Fatalf("removed replacement: %q %v", data, err)
	}
}

func TestBundleReview_RestrictiveUmask(t *testing.T) {
	requireOCRFS(t)
	if os.Getenv("OCR_TEST_UMASK") == "" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		for _, mask := range []string{"0200", "0777"} {
			cmd := exec.Command(exe, "-test.run=^TestBundleReview_RestrictiveUmask$")
			cmd.Env = append(os.Environ(), "OCR_TEST_UMASK="+mask)
			output, childErr := cmd.CombinedOutput()
			if childErr != nil {
				t.Errorf("umask %s: %v %s", mask, childErr, output)
			}
		}
		return
	}
	s, work, _, files := testBundleStore(t)
	mask, err := strconv.ParseUint(os.Getenv("OCR_TEST_UMASK"), 8, 32)
	if err != nil {
		t.Fatal(err)
	}
	if mask == 0777 {
		if err = os.Mkdir(filepath.Join(work, "ocr", "vision"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	previous := unix.Umask(int(mask))
	defer unix.Umask(previous)
	key := strings.Repeat("e", 64)
	if err := s.publishBundle("vision", key, files); err != nil {
		if mask == 0777 {
			parent := filepath.Join(work, "ocr", "vision")
			if modeErr := os.Chmod(parent, 0700); modeErr != nil && !os.IsNotExist(modeErr) {
				t.Fatal(modeErr)
			}
			if _, statErr := os.Lstat(filepath.Join(parent, key)); !os.IsNotExist(statErr) {
				t.Fatalf("published partial bundle: %v", statErr)
			}
			entries, readErr := os.ReadDir(parent)
			if readErr != nil || len(entries) != 0 {
				t.Fatalf("left a stage: %v %v", entries, readErr)
			}
			unix.Umask(0077)
			if retryErr := s.publishBundle("vision", key, files); retryErr != nil {
				t.Fatalf("retry failed: %v", retryErr)
			}
			return
		}
		t.Fatal(err)
	}
	if mask == 0777 {
		t.Fatal("accepted inaccessible umask")
	}
	path := filepath.Join(work, "ocr", "vision", key)
	for _, name := range []string{".", "images", "manifest.json", "recipe.json", "pages.jsonl", "images/1.jpg"} {
		info, err := os.Stat(filepath.Join(path, name))
		if err != nil {
			t.Fatal(err)
		}
		expected := os.FileMode(0600)
		if info.IsDir() {
			expected = 0700
		}
		if info.Mode().Perm() != expected {
			t.Fatalf("%s mode %o", name, info.Mode().Perm())
		}
	}
}

func TestBundleReview_EmptyCreatedStagePrivacy(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	parent, err := releaseverify.OpenPrivateDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Close() }()
	for _, tc := range []struct {
		name    string
		mode    os.FileMode
		acl     bool
		removed bool
	}{
		{"inaccessible", 0000, false, true},
		{"owner-read", 0400, false, true},
		{"group-access", 0710, false, false},
		{"acl", 0000, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := ".bundle-" + strings.Repeat("b", 32)
			path := filepath.Join(root, name)
			if e := os.Mkdir(path, 0700); e != nil {
				t.Fatal(e)
			}
			if tc.acl {
				if out, e := exec.Command("/bin/chmod", "+a", "everyone allow read", path).CombinedOutput(); e != nil {
					t.Fatalf("ACL: %v %s", e, out)
				}
			}
			if e := os.Chmod(path, tc.mode); e != nil {
				t.Fatal(e)
			}
			var created unix.Stat_t
			if e := unix.Fstatat(int(parent.Fd()), name, &created, unix.AT_SYMLINK_NOFOLLOW); e != nil {
				t.Fatal(e)
			}
			e := removeEmptyCreatedStage(parent, name, created)
			if (e == nil) != tc.removed {
				t.Fatalf("cleanup: %v", e)
			}
			if !tc.removed {
				if e = os.Remove(path); e != nil {
					t.Fatal(e)
				}
			}
		})
	}
}

func TestBundleReview_TrackedNarrowDirectories(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	parent, err := releaseverify.OpenPrivateDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Close() }()
	for _, nonempty := range []bool{false, true} {
		name := ".bundle-" + strings.Repeat("c", 32)
		path := filepath.Join(root, name)
		if err = os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		entries := make(map[string]createdStageEntry)
		if nonempty {
			if err = os.WriteFile(filepath.Join(path, "file"), []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
			var st unix.Stat_t
			if err = unix.Lstat(filepath.Join(path, "file"), &st); err != nil {
				t.Fatal(err)
			}
			entries["file"] = createdStageEntry{stat: st}
		}
		if err = os.Chmod(path, 0000); err != nil {
			t.Fatal(err)
		}
		var st unix.Stat_t
		if err = unix.Fstatat(int(parent.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			t.Fatal(err)
		}
		entries[""] = createdStageEntry{stat: st, dir: true}
		err = (&createdStage{entries: entries}).remove(parent, root, name)
		if nonempty {
			if err == nil || !strings.Contains(err.Error(), "inaccessible nonempty created stage directory") {
				t.Fatalf("nonempty cleanup: %v", err)
			}
			if err = os.Chmod(path, 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
		} else if err != nil {
			t.Fatalf("empty cleanup: %v", err)
		}
	}
}

func TestBundleReview_EmptyStageCleanupRefusesReplacement(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parentPath := filepath.Join(root, "parent")
	if err = os.Mkdir(parentPath, 0700); err != nil {
		t.Fatal(err)
	}
	parent, err := releaseverify.OpenPrivateDirectory(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Close() }()
	name := ".bundle-" + strings.Repeat("a", 32)
	path := filepath.Join(parentPath, name)
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	var created unix.Stat_t
	if err = unix.Fstatat(int(parent.Fd()), name, &created, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, "unexpected"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = removeEmptyCreatedStage(parent, name, created); err == nil {
		t.Fatal("removed nonempty stage")
	}
	if _, err = os.Stat(filepath.Join(path, "unexpected")); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path, path+"-saved"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err = removeEmptyCreatedStage(parent, name, created); err == nil {
		t.Fatal("removed replacement stage")
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
