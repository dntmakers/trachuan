package ocr

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestLedger_CapsAndUncertainReservation(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed := filepath.Join(root, "managed")
	work := filepath.Join(root, "work")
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
	if runtime.GOOS != "darwin" {
		if err == nil {
			_ = l.Close()
			t.Fatal("accepted ledger without ACL inspection")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	if _, testErr := testBegin(l, "vision", cap, "vision-terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := testBegin(l, "vision", cap, "vision-terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}); testErr == nil {
		t.Fatal("exceeded Vision cap")
	}
	if _, testErr := testBegin(l, "claude", cap, "checker-terms", "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", now, 4_630_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr == nil {
		t.Fatal("accepted reservation above user cap")
	}
	id, err := testBegin(l, "claude", cap, "checker-terms", "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", now, 9_280_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"})
	if err != nil {
		t.Fatal(err)
	}
	if _, testErr := testBegin(l, "claude", cap, "checker-terms", "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", now, 4_640_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr == nil {
		t.Fatal("reused unresolved attempt")
	}
	if testErr := l.abandon(id, now.Add(time.Second)); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := testBegin(l, "claude", cap, "checker-terms", "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", now.Add(11*time.Minute), 9_280_000, pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}); testErr == nil {
		t.Fatal("discarded reserved charge")
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if _, testErr := testBegin(l, "vision", cap, "vision-terms", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}); testErr == nil {
		t.Fatal("lost debit on reopen")
	}
}
