package ocr

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLedgerInit_RefusesCheckpointWithoutLedgerBeforeWriting(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	if err := os.Mkdir(managed, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := initializeLedger(managed, work, now); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(managed, "work-root.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(work, "ocr", "ledger.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(work, "ocr")); err != nil {
		t.Fatal(err)
	}
	if err := initializeLedger(managed, work, now); err == nil {
		t.Fatal("accepted checkpoint without ledger")
	}
	if _, err := os.Lstat(filepath.Join(work, "ocr")); !os.IsNotExist(err) {
		t.Fatal("created ledger directory for damaged state")
	}
}

func TestLedgerInit_RefusesManagedDirectoryAsWorkRoot(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if initErr := initializeLedger(root, root, time.Now()); initErr == nil {
		t.Fatal("accepted managed directory as work root")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("changed managed directory: %v %v", entries, err)
	}
}

func TestLedgerCleanup_KeepsUnownedNamesAndHardlinks(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	if err := os.Mkdir(managed, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	if err := initializeLedger(managed, work, time.Now()); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(managed, ".ocr-state-backup")
	linked := filepath.Join(managed, ".ocr-state-"+strings.Repeat("a", 32))
	target := filepath.Join(root, "target")
	if err := os.WriteFile(backup, []byte("backup"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("target"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(target, linked); err != nil {
		t.Fatal(err)
	}
	l, _ := openLedger(managed, work)
	if l != nil {
		_ = l.Close()
	}
	for _, path := range []string{backup, linked, target} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("removed %s: %v", path, err)
		}
	}
}

func TestLedgerInit_InterruptedStagingDoesNotBlockInit(t *testing.T) {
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
	if testErr := os.Mkdir(filepath.Join(work, ".ocr-init-"+strings.Repeat("b", 32)), 0700); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := initializeLedger(managed, work, time.Now()); testErr != nil {
		t.Fatal(testErr)
	}
	if _, err := os.Stat(filepath.Join(work, "ocr", "ledger.jsonl")); err != nil {
		t.Fatal(err)
	}
}

func TestLedgerOpen_DamagedStateDoesNotCleanTemporaryFiles(t *testing.T) {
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
	if testErr := initializeLedger(managed, work, time.Now()); testErr != nil {
		t.Fatal(testErr)
	}
	temp := filepath.Join(managed, ".ocr-state-"+strings.Repeat("c", 32))
	if testErr := os.WriteFile(temp, []byte("invented"), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.Remove(filepath.Join(work, "ocr", "ledger.jsonl")); testErr != nil {
		t.Fatal(testErr)
	}
	l, openErr := openLedger(managed, work)
	if openErr == nil {
		_ = l.Close()
		t.Fatal("accepted damaged ledger")
	}
	if _, err := os.Stat(temp); err != nil {
		t.Fatalf("removed temporary file before validation: %v", err)
	}
}

func TestLedgerInit_InvalidWorkDoesNotCreateManagedDirectory(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if initErr := initLedgerForHome(home, filepath.Join(home, "missing"), time.Now()); initErr == nil {
		t.Fatal("accepted missing work root")
	}
	if _, err := os.Stat(filepath.Join(home, "Library")); !os.IsNotExist(err) {
		t.Fatal("created managed directories for invalid work root")
	}
}

func TestLedgerInit_FailedStageKeepsHardLinkedGenesis(t *testing.T) {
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
	original := renamePublished
	defer func() { renamePublished = original }()
	target := filepath.Join(root, "linked-genesis")
	stage := ""
	renamePublished = func(dir int, from, to string, replace bool) error {
		if to != "ocr" {
			return original(dir, from, to, replace)
		}
		stage = filepath.Join(work, from, "ledger.jsonl")
		if linkErr := os.Link(stage, target); linkErr != nil {
			return linkErr
		}
		return errors.New("invented publication failure")
	}
	if testErr := initializeLedger(managed, work, time.Now()); testErr == nil {
		t.Fatal("accepted failed publication")
	}
	for _, path := range []string{stage, target} {
		if _, statErr := os.Stat(path); statErr != nil {
			t.Fatalf("removed linked genesis %s: %v", path, statErr)
		}
	}
}
