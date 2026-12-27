package ocr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestLedger_RejectsBrokenHashChain(t *testing.T) {
	id := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	work := "/invented/work"
	at := "2026-12-01T00:00:00Z"
	genesis := ledgerRecord{Kind: "init", Protocol: "body_approval_v1", RunID: id, LedgerID: id, WorkRoot: work, At: at}
	first, err := json.Marshal(genesis)
	if err != nil {
		t.Fatal(err)
	}
	next := ledgerRecord{Kind: "send", RunID: id, Sequence: 1, Previous: hashLine(first), ID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Operation: "oauth", Code: "example", Version: "2025", PDF: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", At: at}
	encode := func() []byte {
		second, encodeErr := json.Marshal(next)
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		data := append(append([]byte{}, first...), '\n')
		data = append(data, second...)
		return append(data, '\n')
	}
	if _, _, testErr := readLedger(encode(), id, work, liveApprovalReader(work)); testErr != nil {
		t.Fatal(testErr)
	}
	next.Previous = "0000000000000000000000000000000000000000000000000000000000000000"
	if _, _, testErr := readLedger(encode(), id, work, liveApprovalReader(work)); testErr == nil {
		t.Fatal("accepted broken ledger chain")
	}
}

func TestLedger_RefusesLinkedCheckpoint(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	if testErr := os.WriteFile(target, []byte("untouched"), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	link := filepath.Join(root, "link")
	if testErr := os.Symlink(target, link); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := publishState(link, []byte("replacement"), true); testErr == nil {
		t.Fatal("accepted linked checkpoint")
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "untouched" {
		t.Fatal("linked target changed")
	}
	hard := filepath.Join(root, "hard")
	if testErr := os.Link(target, hard); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := publishState(hard, []byte("replacement"), true); testErr == nil {
		t.Fatal("accepted hard-linked checkpoint")
	}
}

func TestLedger_AdvancesLaggingCheckpoint(t *testing.T) {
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
	cpPath := filepath.Join(managed, "ledger-checkpoint.json")
	old, err := os.ReadFile(cpPath)
	if err != nil {
		t.Fatal(err)
	}
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	if _, testErr := testBegin(l, "vision", cap, "terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.WriteFile(cpPath, old, 0600); testErr != nil {
		t.Fatal(testErr)
	}
	events := traceRecoverySync(t, work)
	l, err = openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	trace := strings.Join(*events, "|")
	ledgerSync, checkpointRename := strings.Index(trace, "file:OCR ledger"), strings.Index(trace, "rename:ledger-checkpoint.json")
	if ledgerSync < 0 || checkpointRename <= ledgerSync {
		t.Fatalf("unexpected checkpoint recovery order: %v", *events)
	}
	checkpoint, err := readCheckpoint(managed)
	if err != nil || checkpoint.Sequence != 2 {
		t.Fatalf("checkpoint=%+v error=%v", checkpoint, err)
	}
}

func TestLedger_InitCrashBoundaries(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	for _, step := range []string{"genesis", "checkpoint", "pointer", "extra-state"} {
		t.Run(step, func(t *testing.T) {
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
			if step != "pointer" {
				if testErr := os.Remove(filepath.Join(managed, "work-root.json")); testErr != nil {
					t.Fatal(testErr)
				}
			}
			if step == "genesis" {
				if testErr := os.Remove(filepath.Join(managed, "ledger-checkpoint.json")); testErr != nil {
					t.Fatal(testErr)
				}
			}
			if step != "pointer" {
				if testErr := os.WriteFile(filepath.Join(managed, ".ocr-state-"+strings.Repeat("a", 32)), []byte("partial"), 0600); testErr != nil {
					t.Fatal(testErr)
				}
			}
			if step == "extra-state" {
				if testErr := os.Mkdir(filepath.Join(work, "ocr", "pages"), 0700); testErr != nil {
					t.Fatal(testErr)
				}
			}
			err = initializeLedger(managed, work, now)
			if step == "pointer" || step == "extra-state" {
				if err == nil {
					t.Fatal("accepted existing pointer")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, statErr := os.Lstat(filepath.Join(managed, ".ocr-state-"+strings.Repeat("a", 32))); !os.IsNotExist(statErr) {
				t.Fatal("temporary managed state was not cleaned")
			}
			l, err := openLedger(managed, work)
			if err != nil {
				t.Fatal(err)
			}
			if testErr := l.Close(); testErr != nil {
				t.Fatal(testErr)
			}
		})
	}
}
func TestLedger_RejectsRestoredOlderCopy(t *testing.T) {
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
	path := filepath.Join(work, "ocr", "ledger.jsonl")
	older, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	if _, testErr := testBegin(l, "vision", cap, "terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := os.WriteFile(path, older, 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := openLedger(managed, work); testErr == nil {
		t.Fatal("accepted restored older ledger")
	}
}
