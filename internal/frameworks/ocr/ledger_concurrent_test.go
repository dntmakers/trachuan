package ocr

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestLedger_ConcurrentRunsShareFinalDebit(t *testing.T) {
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
	first, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	identity := pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}
	started := make(chan struct{})
	type outcome struct {
		opened bool
		err    error
	}
	result := make(chan outcome, 1)
	go func() {
		close(started)
		second, openErr := openLedger(managed, work)
		if openErr != nil {
			result <- outcome{err: openErr}
			return
		}
		defer func() { _ = second.Close() }()
		_, beginErr := testBegin(second, "vision", cap, "terms", digest, now, 4_640_000, identity)
		result <- outcome{opened: true, err: beginErr}
	}()
	<-started
	if _, testErr := testBegin(first, "vision", cap, "terms", digest, now, 4_640_000, identity); testErr != nil {
		_ = first.Close()
		t.Fatal(testErr)
	}
	if testErr := first.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	if got := <-result; !got.opened || got.err == nil {
		t.Fatalf("concurrent run: opened=%v error=%v", got.opened, got.err)
	}
}
