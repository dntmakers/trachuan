package ocr

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestCreatedStage_RecordsDirectoryWhenOpenFails(t *testing.T) {
	requireOCRFS(t)
	if os.Getenv("OCR_DIRECTORY_LIMIT_TEST") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCreatedStage_RecordsDirectoryWhenOpenFails$")
		cmd.Env = append(os.Environ(), "OCR_DIRECTORY_LIMIT_TEST=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("descriptor limit test: %v\n%s", err, out)
		}
		return
	}
	path := t.TempDir()
	parent, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Close() }()
	if err = unix.Setrlimit(unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: 64, Max: 64}); err != nil {
		t.Fatal(err)
	}
	var fds []*os.File
	for {
		f, openErr := os.Open(os.DevNull)
		if openErr != nil {
			break
		}
		fds = append(fds, f)
	}
	created := &createdStage{entries: make(map[string]createdStageEntry)}
	_, err = created.directory(parent, path, "child", "child")
	for _, f := range fds {
		_ = f.Close()
	}
	if err == nil {
		t.Fatal("directory open succeeded with exhausted descriptors")
	}
	if _, ok := created.entries["child"]; !ok {
		t.Fatal("created directory not recorded")
	}
	if err = created.removeEntry(parent, path, "child", "child"); err != nil {
		t.Fatal(err)
	}
}

func TestCreatedStage_PreservesHardLinkedFile(t *testing.T) {
	path := t.TempDir()
	parent, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = parent.Close() }()
	f, err := os.Create(filepath.Join(path, "file"))
	if err != nil {
		t.Fatal(err)
	}
	created := &createdStage{entries: make(map[string]createdStageEntry)}
	if err = created.record("file", f, false); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if err = os.Link(filepath.Join(path, "file"), filepath.Join(path, "link")); err != nil {
		t.Fatal(err)
	}
	if err = created.removeEntry(parent, path, "file", "file"); err == nil {
		t.Fatal("removed hard-linked file")
	}
	if _, err = os.Stat(filepath.Join(path, "file")); err != nil {
		t.Fatal(err)
	}
}
