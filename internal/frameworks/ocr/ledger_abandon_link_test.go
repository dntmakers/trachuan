package ocr

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestAbandon_RefusesLinkedWorkRoot(t *testing.T) {
	requireOCRFS(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work, link := filepath.Join(home, "work"), filepath.Join(home, "link")
	if err = os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(work, link); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err = initLedgerForHome(home, work, now); err != nil {
		t.Fatal(err)
	}
	l, err := openLedger(filepath.Join(home, "Library", "Application Support", "trachuan", "frameworks-ocr"), work)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	id, err := testBegin(l, "vision", cap, "invented", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", now, 4_640_000, pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"})
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	ledgerPath := filepath.Join(work, "ocr", "ledger.jsonl")
	before, err := os.ReadFile(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = abandonForHome(home, link, id, now); err == nil {
		t.Fatal("abandoned through a linked work root")
	}
	if after, e := os.ReadFile(ledgerPath); e != nil || !bytes.Equal(before, after) {
		t.Fatalf("linked work root changed the ledger: %v", e)
	}
	if err = abandonForHome(home, work, id, now); err != nil {
		t.Fatalf("canonical work root: %v", err)
	}
}
