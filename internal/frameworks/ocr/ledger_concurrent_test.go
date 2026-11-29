package ocr

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/testwait"
	"golang.org/x/sys/unix"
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

func TestLedger_RecoveryTimestampAfterLock(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	if os.Getenv("TRACHUAN_OCR_LOCK_CHILD") == "1" {
		printed := false
		flockLedger = func(fd, mode int) error {
			if !printed {
				fmt.Println("locking")
				printed = true
			}
			return unix.Flock(fd, mode)
		}
		l, err := openLedger(os.Getenv("TRACHUAN_OCR_MANAGED"), os.Getenv("TRACHUAN_OCR_WORK"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = l.Close() }()
		for _, record := range l.records {
			if record.Kind == "uncertain" {
				fmt.Println("uncertain=" + record.At)
				return
			}
		}
		t.Fatal("missing uncertainty record")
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
	old := time.Now().Add(-11 * time.Minute)
	if testErr := initializeLedger(managed, work, old); testErr != nil {
		t.Fatal(testErr)
	}
	l, err := openLedgerAt(managed, work, old)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2000-01-01", VisionRequests: 1, ClaudeUSD: "4.64"}
	if _, testErr := testBegin(l, "vision", cap, "terms", strings.Repeat("b", 64), old, 4_640_000, pageIdentity{Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)}); testErr != nil {
		_ = l.Close()
		t.Fatal(testErr)
	}
	cmd := exec.CommandContext(testwait.Context(t, context.Background()), os.Args[0], "-test.run=^TestLedger_RecoveryTimestampAfterLock$")
	cmd.Env = append(os.Environ(), "TRACHUAN_OCR_LOCK_CHILD=1", "TRACHUAN_OCR_MANAGED="+managed, "TRACHUAN_OCR_WORK="+work)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = l.Close()
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		_ = l.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	reader := bufio.NewReader(stdout)
	line, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "locking" {
		_ = l.Close()
		t.Fatalf("child lock signal %q: %v", line, err)
	}
	released := time.Now().UTC()
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	line, err = reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	stamp, err := time.Parse(time.RFC3339Nano, strings.TrimPrefix(strings.TrimSpace(line), "uncertain="))
	if err != nil || stamp.Before(released) {
		t.Fatalf("recovery timestamp %q precedes lock release %s", line, released.Format(time.RFC3339Nano))
	}
}
