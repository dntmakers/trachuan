package ocr

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLedgerInit_DurablePublicationOrder(t *testing.T) {
	requireOCRFS(t)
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
	usePlatformSync(t)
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
	lock, genesis := strings.Index(joined, "rename:lock"), strings.Index(joined, "rename:ocr")
	checkpoint, pointer := strings.Index(joined, "rename:ledger-checkpoint.json"), strings.Index(joined, "rename:work-root.json")
	if lock < 0 || genesis <= lock || checkpoint <= genesis || pointer <= checkpoint || !strings.Contains(joined[:lock], "file:OCR temporary state") || !strings.Contains(joined, "file:OCR state") || !strings.Contains(joined[checkpoint:pointer], "dir:") || !strings.Contains(joined[pointer:], "dir:") {
		t.Fatalf("unexpected sync order: %v", events)
	}
	for i, event := range events {
		if !strings.HasPrefix(event, "rename:") {
			continue
		}
		if i+2 >= len(events) || !strings.HasPrefix(events[i+1], "dir:") || !strings.HasPrefix(events[i+2], "file:") {
			t.Fatalf("rename lacks directory sync then volume flush: %v", events)
		}
	}
}

func traceRecoverySync(t *testing.T, directory string) *[]string {
	t.Helper()
	usePlatformSync(t)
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
	evidence := strings.Index(joined, "evidence-dir")
	if evidence < 0 {
		t.Fatalf("missing evidence directory sync: %v", events)
	}
	start := evidence + len("evidence-dir")
	ledgerRelative := strings.Index(joined[start:], "file:OCR ledger")
	if ledgerRelative < 0 {
		t.Fatalf("missing ledger sync: %v", events)
	}
	ledger := start + ledgerRelative
	checkpointRelative := strings.Index(joined[ledger:], "rename:ledger-checkpoint.json")
	if checkpointRelative < 0 || !strings.Contains(joined[start:ledger], "file:") {
		t.Fatalf("unexpected recovery order: %v", events)
	}
}

func TestLedgerOpen_FlushesBothVolumesOnResume(t *testing.T) {
	requireOCRFS(t)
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
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if testErr := initializeLedger(managed, work, now); testErr != nil {
		t.Fatal(testErr)
	}
	fileSync, dirSync := syncFile, syncDirectory
	defer func() { syncFile, syncDirectory = fileSync, dirSync }()
	var events []string
	syncFile = func(f *os.File) error { events = append(events, "file:"+f.Name()); return fileSync(f) }
	syncDirectory = func(f *os.File) error {
		got, statErr := f.Stat()
		if statErr == nil {
			for label, path := range map[string]string{"work-dir": filepath.Join(work, "ocr"), "managed-dir": managed} {
				want, pathErr := os.Stat(path)
				if pathErr == nil && os.SameFile(got, want) {
					events = append(events, label)
				}
			}
		}
		return dirSync(f)
	}
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	joined := strings.Join(events, "|")
	workAt, ledgerAt := strings.Index(joined, "work-dir"), strings.Index(joined, "file:OCR ledger")
	managedAt, checkpointAt := strings.Index(joined, "managed-dir"), strings.Index(joined, "file:ledger-checkpoint.json")
	if workAt < 0 || ledgerAt <= workAt || managedAt < 0 || checkpointAt <= managedAt {
		t.Fatalf("resume did not flush directories and volumes: %v", events)
	}
}

func TestLedgerInit_ResumeFlushesWorkRootBeforeCheckpoint(t *testing.T) {
	requireOCRFS(t)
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
	renamed := false
	renamePublished = func(dir int, from, to string, replace bool) error {
		err := rename(dir, from, to, replace)
		if err == nil && to == "ocr" {
			renamed = true
		}
		return err
	}
	syncDirectory = func(f *os.File) error {
		if renamed {
			got, e1 := f.Stat()
			want, e2 := os.Stat(work)
			if e1 == nil && e2 == nil && os.SameFile(got, want) {
				return errors.New("invented interruption")
			}
		}
		return dirSync(f)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if testErr := initializeLedger(managed, work, now); testErr == nil {
		t.Fatal("accepted interrupted parent sync")
	}
	if _, statErr := os.Stat(filepath.Join(work, "ocr", "ledger.jsonl")); statErr != nil {
		t.Fatal(statErr)
	}
	var events []string
	syncFile = func(f *os.File) error { events = append(events, "file:"+f.Name()); return fileSync(f) }
	syncDirectory = func(f *os.File) error {
		got, e1 := f.Stat()
		want, e2 := os.Stat(work)
		if e1 == nil && e2 == nil && os.SameFile(got, want) {
			events = append(events, "work-dir")
		}
		return dirSync(f)
	}
	renamePublished = func(dir int, from, to string, replace bool) error {
		events = append(events, "rename:"+to)
		return rename(dir, from, to, replace)
	}
	if testErr := initializeLedger(managed, work, now); testErr != nil {
		t.Fatal(testErr)
	}
	joined := strings.Join(events, "|")
	parent := strings.Index(joined, "work-dir")
	checkpoint := strings.Index(joined, "rename:ledger-checkpoint.json")
	if parent < 0 || checkpoint <= parent || !strings.Contains(joined[parent:checkpoint], "file:ledger.jsonl") {
		t.Fatalf("resume did not flush parent before checkpoint: %v", events)
	}
}
