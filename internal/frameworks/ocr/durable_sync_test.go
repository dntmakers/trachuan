package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLedgerInit_DurablePublicationOrder(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	if testErr := os.Mkdir(managed, 0700); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.Mkdir(work, 0700); testErr != nil {
		t.Fatal(testErr)
	}
	fileSync, dirSync, rename := syncFile, syncDirectory, renamePublished
	defer func() { syncFile, syncDirectory, renamePublished = fileSync, dirSync, rename }()
	var events []string
	syncFile = func(f *os.File) error { events = append(events, "file:"+f.Name()); return fileSync(f) }
	syncDirectory = func(f *os.File) error { events = append(events, "dir:"+f.Name()); return dirSync(f) }
	renamePublished = func(dir int, from, to string, replace bool) error {
		events = append(events, "rename:"+to)
		return rename(dir, from, to, replace)
	}
	if testErr := initializeLedger(managed, work, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); testErr != nil {
		t.Fatal(testErr)
	}
	joined := strings.Join(events, "|")
	checkpoint, pointer := strings.Index(joined, "rename:ledger-checkpoint.json"), strings.Index(joined, "rename:work-root.json")
	if !strings.Contains(joined, "file:OCR lock") || !strings.Contains(joined, "file:OCR state") || checkpoint < 0 || pointer <= checkpoint || !strings.Contains(joined[checkpoint:pointer], "dir:") || !strings.Contains(joined[pointer:], "dir:") {
		t.Fatalf("unexpected sync order: %v", events)
	}
}

func traceRecoverySync(t *testing.T, directory string) *[]string {
	t.Helper()
	fileSync, dirSync, rename := syncFile, syncDirectory, renamePublished
	t.Cleanup(func() { syncFile, syncDirectory, renamePublished = fileSync, dirSync, rename })
	events := []string{}
	syncFile = func(f *os.File) error { events = append(events, "file:"+f.Name()); return fileSync(f) }
	syncDirectory = func(f *os.File) error {
		got, e1 := f.Stat()
		want, e2 := os.Stat(directory)
		if e1 == nil && e2 == nil && os.SameFile(got, want) {
			events = append(events, "evidence-dir")
		}
		return dirSync(f)
	}
	renamePublished = func(dir int, from, to string, replace bool) error {
		events = append(events, "rename:"+to)
		return rename(dir, from, to, replace)
	}
	return &events
}

func assertRecoveryOrder(t *testing.T, events []string) {
	t.Helper()
	joined := strings.Join(events, "|")
	evidence, ledger, checkpoint := strings.Index(joined, "evidence-dir"), strings.Index(joined, "file:OCR ledger"), strings.Index(joined, "rename:ledger-checkpoint.json")
	if evidence < 0 || ledger <= evidence || checkpoint <= ledger {
		t.Fatalf("unexpected recovery order: %v", events)
	}
}
