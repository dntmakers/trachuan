package ocr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCaptureLedger_EmptyManagedDirectory(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed := filepath.Join(root, "managed")
	work := filepath.Join(root, "work")
	for _, dir := range []string{managed, work} {
		if err = os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	l, err := openLedgerState(context.Background(), managed, work, time.Now, true)
	if l != nil || !errors.Is(err, errOCRNotInitialized) {
		t.Fatalf("empty managed directory: %v", err)
	}
	if err = os.Remove(managed); err != nil {
		t.Fatal(err)
	}
	l, err = openLedgerState(context.Background(), managed, work, time.Now, true)
	if l != nil || !errors.Is(err, errOCRNotInitialized) {
		t.Fatalf("missing managed directory: %v", err)
	}
	l, err = openLedgerState(context.Background(), filepath.Join(root, "missing", "managed"), work, time.Now, true)
	if l != nil || !errors.Is(err, errOCRNotInitialized) {
		t.Fatalf("missing managed ancestor: %v", err)
	}
}

func TestCaptureLedger_NoPointer(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	managed := s.ledger.lock.path
	if err := s.ledger.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(managed, "work-root.json")); err != nil {
		t.Fatal(err)
	}
	l, err := openLedgerState(context.Background(), managed, work, time.Now, true)
	if l != nil || err == nil || errors.Is(err, errOCRNotInitialized) {
		t.Fatalf("missing pointer: %v", err)
	}
}

func TestCaptureLedger_RecoveryAndCheckpointDoNotWrite(t *testing.T) {
	for _, lagging := range []bool{false, true} {
		t.Run(fmt.Sprint("lagging=", lagging), func(t *testing.T) {
			s, work, v, _ := testBundleStore(t)
			l := s.ledger
			managed := l.lock.path
			checkpoint := filepath.Join(managed, "ledger-checkpoint.json")
			old, err := os.ReadFile(checkpoint)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			cap := registry.OCRCap{Code: v.Code, Version: v.Version, SourceSHA256: v.PDFSHA256, ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
			if _, err = testBegin(l, "vision", cap, "terms", v.TermsSHA256, now, 4_640_000, pageIdentity{Bundle: strings.Repeat("e", 64), Page: 1, Image: v.Images[0].SHA256}); err != nil {
				t.Fatal(err)
			}
			if err = l.Close(); err != nil {
				t.Fatal(err)
			}
			if lagging {
				if err = os.WriteFile(checkpoint, old, 0600); err != nil {
					t.Fatal(err)
				}
			}
			ledgerPath := filepath.Join(work, "ocr", "ledger.jsonl")
			beforeLedger, err := os.ReadFile(ledgerPath)
			if err != nil {
				t.Fatal(err)
			}
			beforeCheckpoint, err := os.ReadFile(checkpoint)
			if err != nil {
				t.Fatal(err)
			}
			captureTime := now.Add(time.Hour)
			if lagging {
				captureTime = now
			}
			opened, err := openLedgerState(context.Background(), managed, work, func() time.Time { return captureTime }, true)
			if err == nil {
				_ = opened.Close()
				t.Fatal("accepted recovery")
			}
			afterLedger, err := os.ReadFile(ledgerPath)
			if err != nil || !bytes.Equal(beforeLedger, afterLedger) {
				t.Fatalf("ledger changed: %v", err)
			}
			afterCheckpoint, err := os.ReadFile(checkpoint)
			if err != nil || !bytes.Equal(beforeCheckpoint, afterCheckpoint) {
				t.Fatalf("checkpoint changed: %v", err)
			}
		})
	}
}

func TestCaptureLedger_Cancellation(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	managed := s.ledger.lock.path
	if err := s.ledger.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l, err := openLedgerState(ctx, managed, work, func() time.Time { cancel(); return time.Now() }, true)
	if l != nil {
		_ = l.Close()
		t.Fatal("accepted cancellation")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestCaptureLedger_Valid(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	managed := s.ledger.lock.path
	if err := s.ledger.Close(); err != nil {
		t.Fatal(err)
	}
	l, err := openLedgerState(context.Background(), managed, work, time.Now, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureLedger_RefusesPendingCleanup(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	managed := s.ledger.lock.path
	if err := s.ledger.Close(); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(managed, ".ocr-state-"+strings.Repeat("a", 32))
	data := []byte("synthetic")
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
	l, err := openLedgerState(context.Background(), managed, work, time.Now, true)
	if err == nil {
		_ = l.Close()
		t.Fatal("accepted pending cleanup")
	}
	got, err := os.ReadFile(name)
	if err != nil || string(got) != string(data) {
		t.Fatalf("cleanup changed: %q %v", got, err)
	}
}
