package ocr

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestLedger_InitFromAccountHome(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(home, "work")
	if testErr := os.Mkdir(work, 0700); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := initLedgerForHome(home, work, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); testErr != nil {
		t.Fatal(testErr)
	}
	managed := filepath.Join(home, "Library", "Application Support", "trachuan", "frameworks-ocr")
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
}

func TestLedger_InitAndRecovery(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed := filepath.Join(root, "managed")
	work := filepath.Join(root, "work")
	for _, path := range []string{managed, work} {
		if makeErr := os.Mkdir(path, 0700); makeErr != nil {
			t.Fatal(makeErr)
		}
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if initErr := initializeLedger(managed, work, now); initErr != nil {
		t.Fatal(initErr)
	}
	if initErr := initializeLedger(managed, work, now); initErr == nil {
		t.Fatal("accepted second initialization")
	}
	ledger, err := openLedger(managed, work)
	if runtime.GOOS != "darwin" {
		if err == nil {
			_ = ledger.Close()
			t.Fatal("accepted ledger without supported ACL checks")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if testErr := ledger.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.Remove(filepath.Join(work, "ocr", "ledger.jsonl")); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := openLedger(managed, work); testErr == nil {
		t.Fatal("recreated missing ledger")
	}
}
