package ocr

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestVisionLedger_RejectsChangedPageDuringSend(t *testing.T) {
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
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	bundle := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	provider := func(ctx context.Context, image []byte) (string, error) {
		if testErr := recordSend(ctx, "vision", "terms", digest, now, true); testErr != nil {
			return "", testErr
		}
		markDelivery(ctx, "vision")
		image[0] = 'x'
		return "invented", nil
	}
	if _, testErr := runVision(context.Background(), l, cap, 1, "terms", digest, bundle, [][]byte{[]byte("invented")}, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted changed page image")
	}
}

func TestVisionLedger_RejectsEntirelyEmptyReading(t *testing.T) {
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
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	bundle := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	provider := func(ctx context.Context, _ []byte) (string, error) {
		if testErr := recordSend(ctx, "vision", "terms", digest, now, true); testErr != nil {
			return "", testErr
		}
		markDelivery(ctx, "vision")
		return "", nil
	}
	if _, testErr := runVision(context.Background(), l, cap, 1, "terms", digest, bundle, [][]byte{[]byte("invented")}, func() time.Time { return now }, provider); testErr == nil {
		t.Fatal("accepted empty reading")
	}
}

func TestVisionLedger_RecoversPageWrittenBeforeLedgerRecord(t *testing.T) {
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
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	bundle := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	image := []byte("invented")
	identity := pageIdentity{Bundle: bundle, Page: 1, Image: hashLine(image)}
	id, err := l.begin("vision", cap, "terms", digest, now, 4_640_000, identity)
	if err != nil {
		t.Fatal(err)
	}
	if testErr := l.append(ledgerRecord{Kind: "page", ID: id, At: now.Format(time.RFC3339Nano), Reading: digest}); testErr == nil {
		t.Fatal("accepted page without a send")
	}
	if testErr := recordSend(withLedgerScope(context.Background(), l, cap, id), "vision", "terms", digest, now, true); testErr != nil {
		t.Fatal(testErr)
	}
	dir, err := pageDir(work)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(pageReading{Bundle: bundle, Page: 1, Image: identity.Image, Attempt: id, Text: "invented reading"})
	if err != nil {
		t.Fatal(err)
	}
	if testErr := writeExclusive(filepath.Join(dir, hashLine(data)+".json"), data); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	calls := 0
	provider := func(context.Context, []byte) (string, error) { calls++; return "unused", nil }
	texts, err := runVision(context.Background(), l, cap, 1, "terms", digest, bundle, [][]byte{image}, func() time.Time { return now }, provider)
	if err != nil || calls != 0 || len(texts) != 1 || texts[0] != "invented reading" {
		t.Fatalf("calls=%d texts=%v error=%v", calls, texts, err)
	}
	cap.VisionRequests = 2
	if _, testErr := l.begin("vision", cap, "terms", digest, now, 4_640_000, identity); testErr == nil {
		t.Fatal("accepted a second debit for a completed page")
	}
}

func TestVisionLedger_ResumesFortySevenPages(t *testing.T) {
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
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 48, ClaudeUSD: "4.64"}
	digest := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	bundle := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	images := make([][]byte, 48)
	for i := range images {
		images[i] = []byte("invented page")
	}
	calls := 0
	provider := func(ctx context.Context, _ []byte) (string, error) {
		if testErr := recordSend(ctx, "vision", "vision-terms", digest, now, true); testErr != nil {
			return "", testErr
		}
		markDelivery(ctx, "vision")
		calls++
		return "invented reading", nil
	}
	if _, testErr := runVision(context.Background(), l, cap, 47, "vision-terms", digest, bundle, images[:47], func() time.Time { return now }, provider); testErr != nil {
		t.Fatal(testErr)
	}
	if calls != 47 {
		t.Fatalf("first calls=%d", calls)
	}
	if _, testErr := runVision(context.Background(), l, cap, 47, "vision-terms", digest, bundle, images[:47], func() time.Time { return now }, nil); testErr != nil || calls != 47 {
		t.Fatalf("offline reuse error=%v", testErr)
	}
	if _, testErr := runVision(context.Background(), l, cap, 47, "vision-terms", digest, bundle, images, func() time.Time { return now }, provider); testErr == nil || calls != 47 {
		t.Fatal("lower request cap was exceeded")
	}
	dir, err := pageDir(work)
	if err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(dir, ".ocr-state-crashed")
	if testErr := os.WriteFile(temp, []byte("partial"), 0600); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	texts, err := runVision(context.Background(), l, cap, 48, "vision-terms", digest, bundle, images, func() time.Time { return now }, provider)
	if err != nil || calls != 48 || len(texts) != 48 {
		t.Fatalf("calls=%d pages=%d error=%v", calls, len(texts), err)
	}
	if _, err := os.Lstat(temp); !os.IsNotExist(err) {
		t.Fatal("crashed temporary page was not cleaned")
	}
}
