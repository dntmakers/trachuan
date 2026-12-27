package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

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
		if testErr := recordSend(ctx, "oauth", "", "", now, true); testErr != nil {
			return "", testErr
		}
		if testErr := testPaidSend(ctx, "vision", "terms", digest, now); testErr != nil {
			return "", testErr
		}
		markDelivery(ctx, "vision")
		image[0] = 'x'
		return "invented", nil
	}
	if _, testErr := runVision(context.Background(), l, cap, 1, "terms", digest, bundle, [][]byte{[]byte("invented")}, func() time.Time { return now }, provider); testErr == nil || !strings.Contains(testErr.Error(), "image changed") {
		t.Fatalf("unexpected error: %v", testErr)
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
		if testErr := recordSend(ctx, "oauth", "", "", now, true); testErr != nil {
			return "", testErr
		}
		if testErr := testPaidSend(ctx, "vision", "terms", digest, now); testErr != nil {
			return "", testErr
		}
		markDelivery(ctx, "vision")
		return "", nil
	}
	if _, testErr := runVision(context.Background(), l, cap, 1, "terms", digest, bundle, [][]byte{[]byte("invented")}, func() time.Time { return now }, provider); testErr == nil || !strings.Contains(testErr.Error(), "empty OCR reading") {
		t.Fatalf("unexpected error: %v", testErr)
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
	id, err := testBegin(l, "vision", cap, "terms", digest, now, 4_640_000, identity)
	if err != nil {
		t.Fatal(err)
	}
	if testErr := l.append(ledgerRecord{Kind: "page", ID: id, At: now.Format(time.RFC3339Nano), Reading: digest}); testErr == nil {
		t.Fatal("accepted page without a send")
	}
	if testErr := testPaidSend(withLedgerScope(context.Background(), l, cap, id), "vision", "terms", digest, now); testErr != nil {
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
	if testErr := l.append(ledgerRecord{Kind: "page_evidence", ID: id, At: now.Format(time.RFC3339Nano), Reading: hashLine(data)}); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := writeExclusive(filepath.Join(dir, hashLine(data)+".json"), data); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	events := traceRecoverySync(t, dir)
	l, err = openLedgerAt(managed, work, now)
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
	assertRecoveryOrder(t, *events)
	cap.VisionRequests = 2
	if _, testErr := testBegin(l, "vision", cap, "terms", digest, now, 4_640_000, identity); testErr == nil {
		t.Fatal("accepted a second debit for a completed page")
	}
}

func TestVisionLedger_ResumesFortySevenPages(t *testing.T) {
	t.Parallel()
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
		if testErr := recordSend(ctx, "oauth", "", "", now, true); testErr != nil {
			return "", testErr
		}
		if testErr := testPaidSend(ctx, "vision", "vision-terms", digest, now); testErr != nil {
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
	temp := filepath.Join(dir, ".ocr-state-"+strings.Repeat("a", 32))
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

func TestVisionLedger_AuthenticationFailureHasNoDebit(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	terms, err := json.Marshal(reg.OCRProviderTerms[googleTermsID])
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return now }, requireAudit: true, capRegistry: testCapRegistry(cap), token: func(context.Context, []byte) (string, error) { return "", errors.New("authentication failure") }}
	_, err = runVision(context.Background(), l, cap, 1, googleTermsID, hashLine(terms), strings.Repeat("c", 64), [][]byte{[]byte("invented")}, func() time.Time { return now }, client.Recognize)
	if err == nil {
		t.Fatal("accepted failed authentication")
	}
	for _, record := range l.records {
		if record.Kind == "vision" {
			t.Fatal("charged for failed preparation")
		}
	}
}
