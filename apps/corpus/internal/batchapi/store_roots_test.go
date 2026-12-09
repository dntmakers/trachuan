package batchapi

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/config"
)

func testPrivateFile(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || int(st.Uid) != os.Geteuid() {
		return errors.New("test private file check failed")
	}
	return nil
}

func contractCode(err error) string {
	var contract *ContractError
	if errors.As(err, &contract) {
		return contract.Code
	}
	return ""
}

func rootsEnv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestResolveStoreRoots_RequiresDisjointAbsoluteRoots(t *testing.T) {
	base := t.TempDir()
	ocr, submissions, checkpoints, artifacts := filepath.Join(base, "ocr"), filepath.Join(base, "submissions"), filepath.Join(base, "checkpoints"), filepath.Join(base, "artifacts")
	for _, dir := range []string{ocr, submissions, checkpoints, artifacts} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	linked := filepath.Join(base, "linked")
	if err := os.Symlink(ocr, linked); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(base, "dangling")
	if err := os.Symlink(filepath.Join(submissions, "later"), dangling); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{CheckpointDir: checkpoints, Artifacts: artifacts}
	for name, env := range map[string]map[string]string{
		"missing ocr":         {"CORPUS_SUBMISSIONS_DIR": submissions},
		"missing submissions": {"CORPUS_OCR_STORE": ocr},
		"relative ocr":        {"CORPUS_OCR_STORE": "ocr", "CORPUS_SUBMISSIONS_DIR": submissions},
		"equal":               {"CORPUS_OCR_STORE": ocr, "CORPUS_SUBMISSIONS_DIR": ocr},
		"equal through link":  {"CORPUS_OCR_STORE": ocr, "CORPUS_SUBMISSIONS_DIR": linked},
		"submissions nested":  {"CORPUS_OCR_STORE": ocr, "CORPUS_SUBMISSIONS_DIR": filepath.Join(linked, "submissions")},
		"ocr nested":          {"CORPUS_OCR_STORE": filepath.Join(submissions, "ocr"), "CORPUS_SUBMISSIONS_DIR": submissions},
		"in checkpoints":      {"CORPUS_OCR_STORE": ocr, "CORPUS_SUBMISSIONS_DIR": filepath.Join(checkpoints, "submissions")},
		"in artifacts":        {"CORPUS_OCR_STORE": ocr, "CORPUS_SUBMISSIONS_DIR": filepath.Join(artifacts, "submissions")},
		"dangling leaf":       {"CORPUS_OCR_STORE": dangling, "CORPUS_SUBMISSIONS_DIR": submissions},
		"dangling parent":     {"CORPUS_OCR_STORE": filepath.Join(dangling, "ocr"), "CORPUS_SUBMISSIONS_DIR": submissions},
	} {
		t.Run(name, func(t *testing.T) {
			if roots, err := ResolveStoreRoots(cfg, rootsEnv(env)); contractCode(err) != CodeGuardMissing {
				t.Fatalf("roots %+v error %v", roots, err)
			}
		})
	}
	if _, err := ResolveStoreRoots(config.Config{Artifacts: artifacts}, rootsEnv(map[string]string{"CORPUS_OCR_STORE": ocr, "CORPUS_SUBMISSIONS_DIR": submissions})); contractCode(err) != CodeGuardMissing {
		t.Fatalf("missing checkpoint directory: %v", err)
	}
	roots, err := ResolveStoreRoots(cfg, rootsEnv(map[string]string{"CORPUS_OCR_STORE": linked, "CORPUS_SUBMISSIONS_DIR": filepath.Join(submissions, "new")}))
	resolvedOCR, _ := filepath.EvalSymlinks(ocr)
	resolvedSubmissions, _ := filepath.EvalSymlinks(submissions)
	if err != nil || roots.OCR != resolvedOCR || roots.Submissions != filepath.Join(resolvedSubmissions, "new") {
		t.Fatalf("roots %+v error %v", roots, err)
	}
}

func TestStoreMarker_AbsentRootOrMarkerIsAbsent(t *testing.T) {
	for _, root := range []string{filepath.Join(t.TempDir(), "missing"), t.TempDir()} {
		marker, err := ReadStoreMarker(root, testPrivateFile)
		if err != nil || marker.Exists {
			t.Fatalf("%s: marker %+v error %v", root, marker, err)
		}
	}
}

func TestStoreMarker_PublishesExactPrivateBytesOnce(t *testing.T) {
	root := t.TempDir()
	if err := PublishStoreMarker(root, 101, testPrivateFile); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, StoreMarkerName))
	if err != nil || string(data) != `{"baseline_sequence":101,"contract":"batch_response_v2"}`+"\n" {
		t.Fatalf("marker %q error %v", data, err)
	}
	info, err := os.Lstat(filepath.Join(root, StoreMarkerName))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("marker mode %v error %v", info.Mode(), err)
	}
	marker, err := ReadStoreMarker(root, testPrivateFile)
	if err != nil || !marker.Exists || marker.Baseline != 101 {
		t.Fatalf("marker %+v error %v", marker, err)
	}
	if err = PublishStoreMarker(root, 101, testPrivateFile); err != nil {
		t.Fatalf("identical marker refused: %v", err)
	}
	if err = PublishStoreMarker(root, 102, testPrivateFile); contractCode(err) != CodeMarkerInvalid {
		t.Fatalf("other baseline replaced the marker: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries %v error %v", entries, err)
	}
}

func TestStoreMarker_RefusesUnsafeOrMalformedFiles(t *testing.T) {
	valid := `{"baseline_sequence":101,"contract":"batch_response_v2"}` + "\n"
	for name, setup := range map[string]func(t *testing.T, root string){
		"no newline": func(t *testing.T, root string) { writeMarker(t, root, strings.TrimSuffix(valid, "\n"), 0600) },
		"spaced": func(t *testing.T, root string) {
			writeMarker(t, root, strings.Replace(valid, ":101", ": 101", 1), 0600)
		},
		"leading zero":    func(t *testing.T, root string) { writeMarker(t, root, strings.Replace(valid, "101", "0101", 1), 0600) },
		"zero baseline":   func(t *testing.T, root string) { writeMarker(t, root, strings.Replace(valid, "101", "0", 1), 0600) },
		"other contract":  func(t *testing.T, root string) { writeMarker(t, root, strings.Replace(valid, "_v2", "_v3", 1), 0600) },
		"extra field":     func(t *testing.T, root string) { writeMarker(t, root, strings.Replace(valid, "{", `{"x":1,`, 1), 0600) },
		"too large":       func(t *testing.T, root string) { writeMarker(t, root, valid+strings.Repeat(" ", 1024), 0600) },
		"group readable":  func(t *testing.T, root string) { writeMarker(t, root, valid, 0640) },
		"directory entry": func(t *testing.T, root string) { mustMkdir(t, filepath.Join(root, StoreMarkerName)) },
		"symlink": func(t *testing.T, root string) {
			other := filepath.Join(t.TempDir(), "marker")
			if err := os.WriteFile(other, []byte(valid), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other, filepath.Join(root, StoreMarkerName)); err != nil {
				t.Fatal(err)
			}
		},
		"hard link": func(t *testing.T, root string) {
			writeMarker(t, root, valid, 0600)
			if err := os.Link(filepath.Join(root, StoreMarkerName), filepath.Join(root, "second")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			setup(t, root)
			if marker, err := ReadStoreMarker(root, testPrivateFile); contractCode(err) != CodeMarkerInvalid {
				t.Fatalf("marker %+v error %v", marker, err)
			}
		})
	}
	file := filepath.Join(t.TempDir(), "root")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStoreMarker(file, testPrivateFile); contractCode(err) != CodeMarkerInvalid {
		t.Fatalf("root file accepted: %v", err)
	}
}

func writeMarker(t *testing.T, root, data string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(root, StoreMarkerName)
	if err := os.WriteFile(path, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
}

func TestStoreMarker_ProductionCheckNeedsMacOS(t *testing.T) {
	root := t.TempDir()
	if err := PublishStoreMarker(root, 101, testPrivateFile); err != nil {
		t.Fatal(err)
	}
	marker, err := ReadStoreMarker(root, nil)
	if runtime.GOOS == "darwin" {
		if err != nil || !marker.Exists || marker.Baseline != 101 {
			t.Fatalf("production check refused a private marker: %+v %v", marker, err)
		}
		return
	}
	if contractCode(err) != CodeMarkerInvalid || !marker.Exists {
		t.Fatalf("production check accepted a marker without ACL inspection: %+v %v", marker, err)
	}
}

func TestStoreMarker_ReadFailureIsNotAnEntry(t *testing.T) {
	file := filepath.Join(t.TempDir(), "root")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if marker, err := ReadStoreMarker(file, testPrivateFile); contractCode(err) != CodeMarkerInvalid || marker.Exists {
		t.Fatalf("root file: %+v %v", marker, err)
	}
	if os.Geteuid() == 0 {
		return
	}
	root := t.TempDir()
	if err := os.Chmod(root, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0700) })
	if marker, err := ReadStoreMarker(root, testPrivateFile); contractCode(err) != CodeMarkerInvalid || marker.Exists {
		t.Fatalf("unreadable root: %+v %v", marker, err)
	}
}
