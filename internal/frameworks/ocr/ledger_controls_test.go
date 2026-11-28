package ocr

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestLedger_RefusesChangedControlStateBeforeDebit(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	for _, change := range []string{"pointer-missing", "checkpoint-modified"} {
		t.Run(change, func(t *testing.T) {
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
			l, err := openLedger(managed, work)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			if change == "pointer-missing" {
				err = os.Remove(filepath.Join(managed, "work-root.json"))
			} else {
				err = os.WriteFile(filepath.Join(managed, "ledger-checkpoint.json"), []byte(`{}`), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
			identity := pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}
			if _, testErr := testBegin(l, "vision", cap, "terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, identity); testErr == nil {
				t.Fatal("accepted changed control state")
			}
		})
	}
}
