package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"runtime"

	"danny.vn/trachuan/internal/frameworks/registry"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLedgerInit_RefusesCheckpointWithoutLedgerBeforeWriting(t *testing.T) {
	requireOCRFS(t)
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
	requireOCRFS(t)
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
	requireOCRFS(t)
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
	l, openErr := openLedger(managed, work)
	if openErr != nil {
		t.Fatal(openErr)
	}
	_ = l.Close()
	for _, path := range []string{backup, linked, target} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("removed %s: %v", path, err)
		}
	}
}

func TestLedgerInit_InterruptedStagingDoesNotBlockInit(t *testing.T) {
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

func TestLedgerOpen_UnidentifiedEvidenceDoesNotCleanTemporaryFiles(t *testing.T) {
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
	if testErr := initializeLedger(managed, work, time.Now()); testErr != nil {
		t.Fatal(testErr)
	}
	temp := filepath.Join(managed, ".ocr-state-"+strings.Repeat("d", 32))
	if testErr := os.WriteFile(temp, []byte("invented"), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	dir := filepath.Join(work, "ocr", "calls")
	if testErr := os.Mkdir(dir, 0700); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.WriteFile(filepath.Join(dir, strings.Repeat("e", 32)+".json"), []byte("{}"), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	l, openErr := openLedger(managed, work)
	if openErr == nil {
		_ = l.Close()
		t.Fatal("accepted unidentified evidence")
	}
	if _, statErr := os.Stat(temp); statErr != nil {
		t.Fatalf("removed temporary file before evidence validation: %v", statErr)
	}
}

func TestLedgerLive_DamagedStateDoesNotCleanTemporaryFiles(t *testing.T) {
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	dir := filepath.Join(work, "ocr", "calls")
	if testErr := os.Mkdir(dir, 0700); testErr != nil {
		t.Fatal(testErr)
	}
	temp := filepath.Join(dir, ".ocr-state-"+strings.Repeat("f", 32))
	if testErr := os.WriteFile(temp, []byte("invented"), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.WriteFile(filepath.Join(work, "ocr", "ledger.jsonl"), []byte("damaged\n"), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.reconcilePublishedEvidence(now); testErr == nil {
		t.Fatal("accepted changed live ledger")
	}
	if _, statErr := os.Stat(temp); statErr != nil {
		t.Fatalf("removed temporary file after ledger changed: %v", statErr)
	}
}

func TestLedgerOpen_ValidatesWorkBeforeCheckpointAdvance(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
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
	checkpoint := filepath.Join(managed, "ledger-checkpoint.json")
	before, err := os.ReadFile(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	ctx := withLedgerScope(context.Background(), l, cap, "")
	if testErr := recordSend(ctx, "oauth", "", "", now, true); testErr != nil {
		_ = l.Close()
		t.Fatal(testErr)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.WriteFile(checkpoint, before, 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.WriteFile(filepath.Join(work, "ocr", "unidentified.json"), []byte("{}"), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	reopened, openErr := openLedgerAt(managed, work, now)
	if openErr == nil {
		_ = reopened.Close()
		t.Fatal("accepted unidentified OCR file")
	}
	after, err := os.ReadFile(checkpoint)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("advanced checkpoint before validating work files")
	}
}

func TestLedgerOpen_HardLinkedPageIsDamaged(t *testing.T) {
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest, bundle := strings.Repeat("b", 64), strings.Repeat("c", 64)
	provider := func(ctx context.Context, _ []byte) (string, error) {
		if testErr := recordSend(ctx, "oauth", "", "", now, true); testErr != nil {
			return "", testErr
		}
		if testErr := testPaidSend(ctx, "vision", "terms", digest, now); testErr != nil {
			return "", testErr
		}
		markDelivery(ctx, "vision")
		return "invented", nil
	}
	if _, testErr := runVision(context.Background(), l, cap, 1, "terms", digest, bundle, [][]byte{[]byte("invented")}, func() time.Time { return now }, provider); testErr != nil {
		t.Fatal(testErr)
	}
	attempts, err := l.attempts()
	if err != nil {
		t.Fatal(err)
	}
	var id, reading string
	for key, attempt := range attempts {
		id, reading = key, attempt.reading
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.Link(filepath.Join(work, "ocr", "pages", reading+".json"), filepath.Join(root, "hardlink")); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	attempts, err = l.attempts()
	if err != nil || attempts[id].state != stateDamaged {
		t.Fatalf("linked page state=%s error=%v", attempts[id].state, err)
	}
}

func TestLedgerInit_UnknownManagedEntryCausesNoWrites(t *testing.T) {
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
	temp := filepath.Join(managed, ".ocr-state-"+strings.Repeat("a", 32))
	if testErr := os.WriteFile(temp, []byte("invented"), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.WriteFile(filepath.Join(managed, "unowned"), []byte("invented"), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if initErr := initializeLedger(managed, work, time.Now()); initErr == nil {
		t.Fatal("accepted unknown managed entry")
	}
	if _, statErr := os.Lstat(filepath.Join(managed, "lock")); !os.IsNotExist(statErr) {
		t.Fatal("created lock before validating managed entries")
	}
	if _, statErr := os.Lstat(temp); statErr != nil {
		t.Fatal("removed temporary file before validating managed entries")
	}
}

func TestLedgerInit_RefusesRebindAfterControlFilesLost(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed, first, second := filepath.Join(root, "managed"), filepath.Join(root, "first"), filepath.Join(root, "second")
	for _, path := range []string{managed, first, second} {
		if testErr := os.Mkdir(path, 0700); testErr != nil {
			t.Fatal(testErr)
		}
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if testErr := initializeLedger(managed, first, now); testErr != nil {
		t.Fatal(testErr)
	}
	before, err := os.ReadFile(filepath.Join(managed, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"work-root.json", "ledger-checkpoint.json"} {
		if testErr := os.Remove(filepath.Join(managed, name)); testErr != nil {
			t.Fatal(testErr)
		}
	}
	if testErr := initializeLedger(managed, second, now); testErr == nil {
		t.Fatal("rebound ledger to a different work root")
	}
	if _, statErr := os.Lstat(filepath.Join(second, "ocr")); !os.IsNotExist(statErr) {
		t.Fatal("created a ledger at the wrong root")
	}
	after, err := os.ReadFile(filepath.Join(managed, "lock"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("changed original lock binding")
	}
}

func TestLedgerInit_RefusesBoundLockWithoutLedger(t *testing.T) {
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
	for _, path := range []string{filepath.Join(managed, "work-root.json"), filepath.Join(managed, "ledger-checkpoint.json"), filepath.Join(work, "ocr", "ledger.jsonl")} {
		if testErr := os.Remove(path); testErr != nil {
			t.Fatal(testErr)
		}
	}
	if testErr := os.Remove(filepath.Join(work, "ocr")); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := initializeLedger(managed, work, now); testErr == nil {
		t.Fatal("recreated ledger for an existing lock binding")
	}
	if _, statErr := os.Lstat(filepath.Join(work, "ocr")); !os.IsNotExist(statErr) {
		t.Fatal("created OCR state despite lost ledger")
	}
}

func TestLedgerInit_RefusesExistingUnboundLock(t *testing.T) {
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
	if testErr := os.WriteFile(filepath.Join(managed, "lock"), nil, 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := initializeLedger(managed, work, time.Now()); testErr == nil {
		t.Fatal("accepted existing unbound lock")
	}
	if _, statErr := os.Lstat(filepath.Join(work, "ocr")); !os.IsNotExist(statErr) {
		t.Fatal("created OCR state for unbound lock")
	}
}

func TestLedgerLock_BindsGenesisAndDetectsTampering(t *testing.T) {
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	binding, _, err := readLockBinding(l.lock)
	if err != nil || binding.WorkRoot != work || binding.LedgerID != l.records[0].LedgerID {
		_ = l.Close()
		t.Fatal("lock does not bind genesis")
	}
	binding.LedgerID = strings.Repeat("a", 32)
	if binding.LedgerID == l.records[0].LedgerID {
		binding.LedgerID = strings.Repeat("b", 32)
	}
	data, err := json.Marshal(binding)
	if err != nil {
		_ = l.Close()
		t.Fatal(err)
	}
	if testErr := os.WriteFile(filepath.Join(managed, "lock"), data, 0600); testErr != nil {
		_ = l.Close()
		t.Fatal(testErr)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("c", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	if testErr := recordSend(withLedgerScope(context.Background(), l, cap, ""), "oauth", "", "", now, true); testErr == nil {
		_ = l.Close()
		t.Fatal("accepted changed lock binding")
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	if reopened, openErr := openLedgerAt(managed, work, now); openErr == nil {
		_ = reopened.Close()
		t.Fatal("opened ledger with mismatched lock binding")
	}
}
