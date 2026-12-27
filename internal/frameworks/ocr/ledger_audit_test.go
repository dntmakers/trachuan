package ocr

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestLedgerAudit_RejectsUnapprovedCapBeforeNetwork(t *testing.T) {
	approved := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	forged := approved
	forged.VisionRequests = 48
	calls := 0
	c := &Client{requireAudit: true, capRegistry: testCapRegistry(approved), token: func(context.Context, []byte) (string, error) { calls++; return "synthetic", nil }}
	ctx := withLedgerScope(context.Background(), &ledger{}, forged, "")
	if _, testErr := c.Recognize(ctx, []byte("invented")); testErr == nil || calls != 0 {
		t.Fatalf("calls=%d error=%v", calls, testErr)
	}
}

func TestLedgerAudit_RequiresFreshClaudePreflight(t *testing.T) {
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
	ctx := withCheckerScope(context.Background(), l, cap, "", digest, "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee")
	if testErr := recordSend(ctx, "count", "terms", digest, now, true); testErr == nil {
		t.Fatal("accepted count without preflight")
	}
	if testErr := testRecordPreflight(ctx, "terms", digest, now); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := recordSend(ctx, "count", "terms", digest, now, true); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := recordSend(ctx, "count", "terms", digest, now, true); testErr == nil {
		t.Fatal("reused stale preflight")
	}
}

func TestLedgerAudit_GoogleOAuthIsPinnedAndRecorded(t *testing.T) {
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
	calls := 0
	transport := oauthAuditTransport{clock: func() time.Time { return now }, base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		record := l.records[len(l.records)-1]
		if record.Kind != "send" || record.Operation != "oauth" || record.TermsID != "" {
			t.Error("missing zero-cost OAuth audit")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"access_token":"synthetic","token_type":"Bearer","expires_in":3600}`)), Header: http.Header{}, Request: r}, nil
	})}
	ctx := withLedgerScope(context.Background(), l, cap, "")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader("invented"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	bad, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://other.invalid/token", strings.NewReader("invented"))
	if err != nil {
		t.Fatal(err)
	}
	if _, testErr := transport.RoundTrip(bad); testErr == nil || calls != 1 {
		t.Fatalf("calls=%d error=%v", calls, testErr)
	}
}

func TestLedgerAudit_ClaudeTokenCallsAreRecorded(t *testing.T) {
	t.Parallel()
	testClaudeTokenCalls(t, false)
}

func TestLedgerAudit_ClaudeBillingPostDoesNotSwitch(t *testing.T) {
	testClaudeTokenCalls(t, true)
}

func TestLedgerAudit_ClaudeBillingPostIncomplete(t *testing.T) {
	t.Parallel()
	testClaudeTokenCalls(t, true, true)
}

func TestLedgerAudit_ClaudeEarlyRefusal(t *testing.T) {
	t.Parallel()
	testClaudeTokenCalls(t, true, false, true)
}

func testClaudeTokenCalls(t *testing.T, billing bool, incomplete ...bool) {
	t.Helper()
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
	termBytes, err := json.Marshal(reg.OCRProviderTerms[claudeTermsID])
	if err != nil {
		t.Fatal(err)
	}
	key := fakeCheckerKey(hashLine(termBytes))
	calls := 0
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return now }, apiKey: "synthetic", requireAudit: true, capRegistry: testCapRegistry(cap), http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 4 && len(incomplete) > 1 && incomplete[1] {
			return &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
		}
		if _, testErr := io.Copy(io.Discard, r.Body); testErr != nil {
			return nil, testErr
		}
		expected := "preflight"
		if calls == 2 {
			expected = "count"
		}
		if calls == 4 {
			expected = "checker"
		}
		send := l.records[len(l.records)-2]
		if send.Kind != "send" || send.Operation != expected || l.records[len(l.records)-1].Kind != "body_approved" {
			t.Errorf("missing %s send audit", expected)
		}
		inputHash, hashErr := pageSetHash([]Page{{Image: []byte("invented"), Text: "invented"}})
		if hashErr != nil || send.InputDigest != hex.EncodeToString(inputHash[:]) {
			t.Error("send audit lacks bound input digest")
		}
		if expected == "count" {
			keyDigest, keyErr := key.digest()
			if keyErr != nil || send.CheckKey != keyDigest {
				t.Error("count audit lacks checker bundle key")
			}
		}
		checkpoint, checkpointErr := readCheckpoint(managed)
		if checkpointErr != nil || checkpoint.Sequence != uint64(len(l.records)-1) {
			t.Error("count checkpoint not synced")
		}
		body := `{"input_tokens":123}`
		if calls == 4 {
			body = `{"stop_reason":"end_turn","usage":{"input_tokens":123,"output_tokens":45},"content":[{"type":"text","text":"{\"wrong_document\":false,\"coverage\":[{\"page\":1,\"readable\":true,\"missing_text\":false}],\"findings\":[]}"}]}`
		}
		if calls == 4 && billing {
			fixture, readErr := os.ReadFile("testdata/claude-credit-refusal.json")
			if readErr != nil {
				return nil, readErr
			}
			response := &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(fixture)), Request: r}
			if len(incomplete) > 0 && incomplete[0] {
				response.ContentLength = int64(len(fixture) + 1)
			}
			return response, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}}
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	_, mismatchErr := runCount(context.Background(), l, cap, pages, key, false, func() time.Time { return now }, func(ctx context.Context, _ []Page) (int64, error) {
		return c.CountTokens(ctx, []Page{{Image: []byte("different"), Text: "invented"}})
	})
	if mismatchErr == nil || calls != 0 {
		t.Fatalf("mismatched count calls=%d error=%v", calls, mismatchErr)
	}
	count, err := runCount(context.Background(), l, cap, pages, key, false, func() time.Time { return now }, func(ctx context.Context, actual []Page) (int64, error) {
		return c.CountTokens(ctx, actual)
	})
	if err != nil || calls != 2 || count.tokens != 123 {
		t.Fatalf("count=%d calls=%d error=%v", count.tokens, calls, err)
	}
	_, usage, err := runChecker(context.Background(), l, cap, pages, count, key, claudeTermsID, hashLine(termBytes), 4_640_000, false, func() time.Time { return now }, func(ctx context.Context, actual []Page) ([]byte, ClaudeUsage, error) {
		return c.claudeRequest(ctx, actual, true)
	})
	if billing {
		if err == nil || calls != 4 {
			t.Fatalf("billing POST did not stop: calls=%d error=%v", calls, err)
		}
		attempts, replayErr := l.attempts()
		if replayErr != nil {
			t.Fatal(replayErr)
		}
		last := l.records[len(l.records)-1]
		attempt := attempts[last.ID]
		if len(incomplete) > 1 && incomplete[1] {
			if last.Kind != "not_sent" || last.Reason != "" || attempt.state != stateNotSent || attempt.cost != 0 {
				t.Fatalf("early refusal settlement: %+v %+v", last, attempt)
			}
			return
		}
		if len(incomplete) > 0 && incomplete[0] {
			if last.Kind != "uncertain" || attempt.state != stateUncertain || attempt.cost != claudeReservation {
				t.Fatalf("incomplete refusal settlement: %+v %+v", last, attempt)
			}
			return
		}
		if last.Kind != "unpriced" || last.Failure != "provider_refusal" || attempt.state != stateUnpriced || attempt.cost != claudeReservation || attempt.evidence != "" {
			t.Fatalf("wrong refusal settlement: %+v %+v", last, attempt)
		}
		for _, record := range l.records {
			if record.Kind == "not_sent" && record.Reason != "" {
				t.Fatal("generating response authorized a switch")
			}
		}
		return
	}
	if err != nil || calls != 4 || !usage.Final || usage.Input != 123 || usage.Output != 45 {
		t.Fatalf("calls=%d usage=%+v error=%v", calls, usage, err)
	}
}

func TestLedgerAudit_VisionUsesDurableSendRecord(t *testing.T) {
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
	termBytes, err := json.Marshal(reg.OCRProviderTerms[googleTermsID])
	if err != nil {
		t.Fatal(err)
	}
	digest := hashLine(termBytes)
	calls := 0
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return now }, token: func(ctx context.Context, _ []byte) (string, error) {
		return "synthetic", recordSend(ctx, "oauth", "", "", now, true)
	}, requireAudit: true, capRegistry: testCapRegistry(cap), http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if _, testErr := io.Copy(io.Discard, r.Body); testErr != nil {
			return nil, testErr
		}
		if l.records[len(l.records)-1].Kind != "body_approved" || l.records[len(l.records)-2].Kind != "send" || l.records[len(l.records)-1].Parent != l.records[len(l.records)-2].ID {
			t.Error("Vision body lacks durable approval")
		}
		checkpoint, checkpointErr := readCheckpoint(managed)
		if checkpointErr != nil || checkpoint.Sequence != uint64(len(l.records)-1) {
			t.Error("send checkpoint not synced")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`)), Header: http.Header{}, Request: r}, nil
	})}}
	badProvider := func(ctx context.Context, _ []byte) (string, error) {
		return c.Recognize(ctx, []byte("different invented page"))
	}
	_, err = runVision(context.Background(), l, cap, 1, googleTermsID, digest, "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", [][]byte{[]byte("invented")}, func() time.Time { return now }, badProvider)
	if err == nil || calls != 0 {
		t.Fatalf("mismatched image calls=%d error=%v", calls, err)
	}
	provider := func(ctx context.Context, image []byte) (string, error) { return c.Recognize(ctx, image) }
	_, err = runVision(context.Background(), l, cap, 1, googleTermsID, digest, "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", [][]byte{[]byte("invented")}, func() time.Time { return now }, provider)
	if err != nil || calls != 1 {
		t.Fatalf("calls=%d error=%v", calls, err)
	}
	attempts, err := replayLedger(l.records)
	if err != nil {
		t.Fatal(err)
	}
	for _, attempt := range attempts {
		if attempt.record.Kind == "vision" && attempt.record.Units != 1 {
			t.Fatal("Vision debit is not one unit")
		}
	}
}

func TestLedgerAudit_RecordBeforeTLSRequestHeaders(t *testing.T) {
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
	identity := pageIdentity{Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)}
	termBytes, err := json.Marshal(reg.OCRProviderTerms[googleTermsID])
	if err != nil {
		t.Fatal(err)
	}
	id, err := testBegin(l, "vision", cap, googleTermsID, hashLine(termBytes), now, 4_640_000, identity)
	if err != nil {
		t.Fatal(err)
	}
	before := uint64(len(l.records) - 1)
	observed := make(chan bool, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checkpoint, readErr := readCheckpoint(managed)
		observed <- readErr == nil && checkpoint.Sequence > before
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return now }, requireAudit: true, capRegistry: testCapRegistry(cap), http: server.Client()}
	snapshot, err := c.checkLocal()
	if err != nil {
		t.Fatal(err)
	}
	ctx := withLedgerScope(context.Background(), l, cap, id)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, strings.NewReader("invented"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Expect", "100-continue")
	resp, err := c.send(req, snapshot, "vision")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if !<-observed {
		t.Fatal("request headers arrived before send checkpoint")
	}
}

func TestLedgerOpen_DoesNotRecreateMissingLock(t *testing.T) {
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
	if err := initializeLedger(managed, work, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(managed, "lock")
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	if l, err := openLedger(managed, work); err == nil {
		_ = l.Close()
		t.Error("opened ledger with missing lock")
	}
	if _, err := os.Lstat(lockPath); !os.IsNotExist(err) {
		t.Error("recreated missing lock")
	}
}

func TestLedgerInit_DoesNotRecreateMissingLock(t *testing.T) {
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
	lockPath := filepath.Join(managed, "lock")
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	if err := initializeLedger(managed, work, now); err == nil {
		t.Error("initialized existing ledger")
	}
	if _, err := os.Lstat(lockPath); !os.IsNotExist(err) {
		t.Error("recreated missing lock")
	}
}
