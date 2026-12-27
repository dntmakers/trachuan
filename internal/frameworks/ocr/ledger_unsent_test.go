package ocr

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestLedger_CrashBeforeNotSentRetainsDebit(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	for _, kind := range []string{"vision", "claude"} {
		t.Run(kind, func(t *testing.T) {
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
			identity := pageIdentity{Bundle: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Page: 1, Image: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}
			op := "vision"
			if kind == "claude" {
				identity = pageIdentity{CheckKey: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", InputDigest: "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"}
				op = "checker"
			}
			id, err := testBegin(l, kind, cap, "terms", digest, now, 4_640_000, identity)
			if err != nil {
				t.Fatal(err)
			}
			scope := withLedgerScope(context.Background(), l, cap, id)
			if testErr := testPaidSend(scope, op, "terms", digest, now); testErr != nil {
				t.Fatal(testErr)
			}
			if testErr := l.Close(); testErr != nil {
				t.Fatal(testErr)
			}
			l, err = openLedgerAt(managed, work, now)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			attempts, err := replayLedger(l.records)
			if err != nil {
				t.Fatal(err)
			}
			if attempts[id].cancelled || (kind == "vision" && attempts[id].record.Units != 1) || (kind == "claude" && attempts[id].cost != claudeReservation) {
				t.Fatal("crash released debit")
			}
			if _, testErr := testBegin(l, kind, cap, "terms", digest, now, 4_640_000, identity); testErr == nil {
				t.Fatal("crash allowed another paid send")
			}
		})
	}
}

func TestVisionLedger_GateRefusalReleasesUnit(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(data)), parse.Default())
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	terms, err := json.Marshal(reg.OCRProviderTerms[googleTermsID])
	if err != nil {
		t.Fatal(err)
	}
	digest := hashLine(terms)
	creds := []byte(`{"type":"service_account","client_email":"a","project_id":"p","private_key":"first"}`)
	refuse := true
	sent := 0
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		if refuse && len(l.records) > 1 && l.records[len(l.records)-1].Kind == "body_approved" && l.records[len(l.records)-2].Operation == "vision" {
			creds = []byte(`{"type":"service_account","client_email":"a","project_id":"p","private_key":"second"}`)
		}
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) { return creds, nil }, now: func() time.Time { return now }, token: func(ctx context.Context, _ []byte) (string, error) {
		return "synthetic", recordSend(ctx, "oauth", "", "", now, true)
	}, requireAudit: true, capRegistry: testCapRegistry(cap), http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, readErr := io.ReadAll(r.Body)
		sent += len(body)
		if readErr != nil {
			return nil, readErr
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`)), Request: r}, nil
	})}}
	provider := func(ctx context.Context, image []byte) (string, error) { return c.Recognize(ctx, image) }
	bundle := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	if _, testErr := runVision(context.Background(), l, cap, 1, googleTermsID, digest, bundle, [][]byte{[]byte("invented")}, func() time.Time { return now }, provider); testErr == nil || sent != 0 {
		t.Fatalf("sent=%d error=%v", sent, testErr)
	}
	attempts, err := replayLedger(l.records)
	if err != nil {
		t.Fatal(err)
	}
	for _, attempt := range attempts {
		if attempt.record.Kind == "vision" && !attempt.cancelled {
			t.Fatal("unsent unit was retained")
		}
	}
	refuse = false
	if _, testErr := runVision(context.Background(), l, cap, 1, googleTermsID, digest, bundle, [][]byte{[]byte("invented")}, func() time.Time { return now }, provider); testErr != nil || sent == 0 {
		t.Fatalf("retry sent=%d error=%v", sent, testErr)
	}
}

func TestCheckerLedger_GateRefusalAfterAuditCancelsWithoutCharge(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(data)), parse.Default())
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
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	terms, err := json.Marshal(reg.OCRProviderTerms[claudeTermsID])
	if err != nil {
		t.Fatal(err)
	}
	digest := hashLine(terms)
	key := fakeCheckerKey(digest)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	creds := []byte(`{"type":"service_account","client_email":"a","project_id":"p","private_key":"first"}`)
	sent := 0
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		if len(l.records) > 0 && l.records[len(l.records)-1].Operation == "checker" {
			creds = []byte(`{"type":"service_account","client_email":"a","project_id":"p","private_key":"second"}`)
		}
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) { return creds, nil }, now: func() time.Time { return now }, apiKey: "synthetic", requireAudit: true, capRegistry: testCapRegistry(cap), http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, readErr := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/messages" {
			sent += len(body)
		}
		if readErr != nil {
			return nil, readErr
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(`{"input_tokens":1}`)), Request: r}, nil
	})}}
	_, _, err = runChecker(context.Background(), l, cap, pages, receipt, key, claudeTermsID, digest, 4_640_000, false, func() time.Time { return now }, func(ctx context.Context, p []Page) ([]byte, ClaudeUsage, error) { return c.claudeRequest(ctx, p, true) })
	if err == nil || sent != 0 {
		t.Fatalf("sent=%d error=%v", sent, err)
	}
	attempts, err := replayLedger(l.records)
	if err != nil {
		t.Fatal(err)
	}
	for _, attempt := range attempts {
		if attempt.record.Kind == "claude" && (!attempt.cancelled || attempt.cost != 0) {
			t.Fatal("gate refusal kept a paid reservation")
		}
	}
}
