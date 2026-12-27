package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestAttemptTransition(t *testing.T) {
	cases := []struct {
		state attemptState
		event string
		want  attemptState
		ok    bool
	}{
		{"", "vision", stateInFlight, true},
		{"", "claude", stateInFlight, true},
		{stateInFlight, "uncertain", stateUncertain, true},
		{stateInFlight, "not_sent", stateNotSent, true},
		{stateInFlight, "abandon", stateAbandoned, true},
		{stateInFlight, "success", stateSucceeded, true},
		{stateInFlight, "failure", stateFailed, true},
		{stateInFlight, "damage", stateDamaged, true},
		{stateUncertain, "page", stateSucceeded, true},
		{stateUncertain, "success", stateSucceeded, true},
		{stateUncertain, "failure", stateFailed, true},
		{stateUncertain, "vision_failed", stateFailed, true},
		{stateUncertain, "unpriced", stateUnpriced, true},
		{stateUncertain, "overrun", stateOverrun, true},
		{stateUncertain, "damage", stateDamaged, true},
		{stateUncertain, "abandon", stateAbandoned, true},
		{stateInFlight, "vision_failed", stateFailed, true},
		{stateInFlight, "page", stateSucceeded, true},
		{stateInFlight, "unpriced", stateUnpriced, true},
		{stateInFlight, "overrun", stateOverrun, true},
		{stateSucceeded, "damage", stateDamaged, true},
		{stateFailed, "damage", stateDamaged, true},
		{stateAbandoned, "damage", stateDamaged, true},
		{stateUnpriced, "damage", stateDamaged, true},
		{stateOverrun, "damage", stateDamaged, true},
		{stateNotSent, "damage", stateDamaged, true},
		{stateDamaged, "supersede", stateDamaged, true},
		{stateSucceeded, "not_sent", "", false},
		{stateUncertain, "uncertain", "", false},
		{stateNotSent, "page", "", false},
		{stateFailed, "success", "", false},
		{stateDamaged, "page", "", false},
		{stateAbandoned, "page", "", false},
		{stateUncertain, "not_sent", stateNotSent, true},
	}
	for _, c := range cases {
		got, err := transitionAttempt(c.state, c.event)
		if (err == nil) != c.ok || (c.ok && got != c.want) {
			t.Errorf("%s + %s = %s, %v", c.state, c.event, got, err)
		}
	}
}

func TestVisionAttempt_BecomesUncertainOnOpen(t *testing.T) {
	requireOCRFS(t)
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	id, err := testBegin(l, "vision", cap, "terms", strings.Repeat("b", 64), now, 4_640_000, pageIdentity{Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if opErr := l.Close(); opErr != nil {
		t.Fatal(opErr)
	}
	l, err = openLedgerAt(managed, work, now.Add(11*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	attempts, err := replayLedger(l.records)
	if err != nil {
		t.Fatal(err)
	}
	if attempts[id].state != stateUncertain {
		t.Fatalf("state=%s", attempts[id].state)
	}
}

func TestLedger_RejectsGenesisWithoutBodyApprovalProtocol(t *testing.T) {
	id := strings.Repeat("a", 32)
	genesis := ledgerRecord{Kind: "init", RunID: strings.Repeat("b", 32), LedgerID: id, WorkRoot: "/invented", At: "2026-12-01T00:00:00Z"}
	data, err := json.Marshal(genesis)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := readLedger(append(data, '\n'), id, "/invented", liveApprovalReader("/invented")); err == nil {
		t.Fatal("accepted genesis without protocol")
	}
}

func TestLedgerReplay_RequiresBodyApprovalForPage(t *testing.T) {
	run, pdf, terms, bundle, image := strings.Repeat("f", 32), strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	at := "2026-12-01T00:00:00Z"
	id, sendID := strings.Repeat("1", 32), strings.Repeat("2", 32)
	records := []ledgerRecord{{Kind: "init"}, {Kind: "send", RunID: run, ID: strings.Repeat("3", 32), Operation: "oauth", Code: "example", Version: "2025", PDF: pdf, At: at}, {Kind: "vision", RunID: run, ID: id, Code: "example", Version: "2025", PDF: pdf, TermsID: "terms", TermsDigest: terms, At: at, Units: 1, Bundle: bundle, Page: 1, Image: image}, {Kind: "send", RunID: run, ID: sendID, Parent: id, Operation: "vision", Code: "example", Version: "2025", PDF: pdf, TermsID: "terms", TermsDigest: terms, At: at}, {Kind: "page", RunID: run, ID: id, At: at, Reading: strings.Repeat("e", 64)}}
	if _, err := replayLedger(records); err == nil {
		t.Fatal("accepted page without body approval")
	}
}

func TestLedgerReplay_RequiresVisionResultAnchor(t *testing.T) {
	run, pdf, terms, bundle, image := strings.Repeat("f", 32), strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	at := "2026-12-01T00:00:00Z"
	id, send := strings.Repeat("1", 32), strings.Repeat("2", 32)
	records := []ledgerRecord{{Kind: "init"}, {Kind: "send", RunID: run, ID: strings.Repeat("3", 32), Operation: "oauth", Code: "example", Version: "2025", PDF: pdf, At: at}, {Kind: "vision", RunID: run, ID: id, Code: "example", Version: "2025", PDF: pdf, TermsID: "terms", TermsDigest: terms, At: at, Units: 1, Bundle: bundle, Page: 1, Image: image}, {Kind: "send", RunID: run, ID: send, Parent: id, Operation: "vision", Code: "example", Version: "2025", PDF: pdf, TermsID: "terms", TermsDigest: terms, At: at}, {Kind: "body_approved", RunID: run, Parent: send, TermsDigest: terms, At: at}, {Kind: "page", RunID: run, ID: id, At: at, Reading: strings.Repeat("e", 64)}}
	if _, err := replayLedger(records); err == nil {
		t.Fatal("accepted page without evidence anchor")
	}
}

func TestLedger_RefusesDebitWithoutTerminalSpace(t *testing.T) {
	requireOCRFS(t)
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	l.registry = testCapRegistry(cap)
	ctx := withLedgerScope(context.Background(), l, cap, "")
	if testErr := recordSend(ctx, "oauth", "", "", now, true); testErr != nil {
		t.Fatal(testErr)
	}
	info, err := l.file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	l.sizeLimit = info.Size() + 2048
	before := len(l.records)
	_, err = l.begin("vision", cap, "terms", strings.Repeat("b", 64), now, 4_640_000, pageIdentity{Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)})
	if err == nil || !strings.Contains(err.Error(), "capacity") || len(l.records) != before {
		t.Fatal("admitted debit without space for terminal records")
	}
}

func TestLedger_ProtectsReservedSpaceUntilTerminal(t *testing.T) {
	requireOCRFS(t)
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	l.registry = testCapRegistry(cap)
	ctx := withLedgerScope(context.Background(), l, cap, "")
	if opErr := recordSend(ctx, "oauth", "", "", now, true); opErr != nil {
		t.Fatal(opErr)
	}
	info, err := l.file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	l.sizeLimit = info.Size() + attemptLedgerReserve + 1024
	id, err := l.begin("vision", cap, "terms", strings.Repeat("b", 64), now, 4_640_000, pageIdentity{Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)})
	if err != nil {
		t.Fatal(err)
	}
	refused := false
	for range 20 {
		if err := recordSend(ctx, "oauth", "", "", now, true); err != nil {
			refused = true
			break
		}
	}
	if !refused {
		t.Fatal("free sends consumed reserved terminal space")
	}
	scoped := withLedgerScope(context.Background(), l, cap, id)
	if opErr := testPaidSend(scoped, "vision", "terms", strings.Repeat("b", 64), now); opErr != nil {
		t.Fatal(opErr)
	}
	if opErr := l.append(ledgerRecord{Kind: "not_sent", ID: id, Parent: scoped.Value(ledgerScopeKey{}).(*ledgerScope).sendID, At: now.Format(time.RFC3339Nano)}); opErr != nil {
		t.Fatal(opErr)
	}
	if err := recordSend(ctx, "oauth", "", "", now, true); err != nil {
		t.Fatal("terminal did not release reservation:", err)
	}
}

func TestLedger_AllowsVisionWhenCheckerSpendingExceedsLowerCap(t *testing.T) {
	requireOCRFS(t)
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	id, err := testBegin(l, "claude", cap, "terms", strings.Repeat("b", 64), now, 4_640_000, pageIdentity{CheckKey: strings.Repeat("c", 64), InputDigest: strings.Repeat("d", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if opErr := l.abandon(id, now); opErr != nil {
		t.Fatal(opErr)
	}
	cap.ClaudeUSD = "1.00"
	if _, err := testBegin(l, "vision", cap, "terms", strings.Repeat("b", 64), now, 1_000_000, pageIdentity{Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)}); err != nil {
		t.Fatalf("checker spending blocked Vision debit: %v", err)
	}
}

func TestLedgerOpen_RecoversUnapprovedPaidSendAsNotSent(t *testing.T) {
	requireOCRFS(t)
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	id, err := testBegin(l, "vision", cap, "terms", strings.Repeat("b", 64), now, 4_640_000, pageIdentity{Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := withLedgerScope(context.Background(), l, cap, id)
	if opErr := recordSend(ctx, "vision", "terms", strings.Repeat("b", 64), now, true); opErr != nil {
		t.Fatal(opErr)
	}
	if opErr := l.Close(); opErr != nil {
		t.Fatal(opErr)
	}
	l, err = openLedgerAt(managed, work, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	attempts, err := replayLedger(l.records)
	if err != nil {
		t.Fatal(err)
	}
	if attempts[id].state != stateNotSent {
		t.Fatalf("state=%s", attempts[id].state)
	}
}

func TestVisionRetry_AbandonedAttemptRequiresRetryFlag(t *testing.T) {
	t.Parallel()
	requireOCRFS(t)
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	digest, bundle, image := strings.Repeat("b", 64), strings.Repeat("c", 64), []byte("invented")
	id, err := testBegin(l, "vision", cap, "terms", digest, now, 4_640_000, pageIdentity{Bundle: bundle, Page: 1, Image: hashLine(image)})
	if err != nil {
		t.Fatal(err)
	}
	if opErr := l.abandon(id, now); opErr != nil {
		t.Fatal(opErr)
	}
	ctx := withLedgerScope(context.Background(), l, cap, "")
	if testErr := recordSend(ctx, "oauth", "", "", now, true); testErr != nil {
		t.Fatal(testErr)
	}
	if _, testErr := l.begin("vision", cap, "terms", digest, now, 4_640_000, pageIdentity{Bundle: bundle, Page: 1, Image: hashLine(image)}); testErr == nil {
		t.Fatal("debit bypassed retry flag")
	}
	calls := 0
	provider := func(ctx context.Context, _ []byte) (string, error) {
		calls++
		if opErr := recordSend(ctx, "oauth", "", "", now, true); opErr != nil {
			return "", opErr
		}
		if opErr := testPaidSend(ctx, "vision", "terms", digest, now); opErr != nil {
			return "", opErr
		}
		markDelivery(ctx, "vision")
		return "invented", nil
	}
	if _, err := runVision(context.Background(), l, cap, 2, "terms", digest, bundle, [][]byte{image}, func() time.Time { return now }, provider); err == nil || calls != 0 {
		t.Fatalf("ordinary retry: calls=%d error=%v", calls, err)
	}
	if _, err := runVision(context.Background(), l, cap, 2, "terms", digest, bundle, [][]byte{image}, func() time.Time { return now }, provider, true); err != nil || calls != 1 {
		t.Fatalf("explicit retry: calls=%d error=%v", calls, err)
	}

}

func TestVisionRetry_DamagedPageIsSuperseded(t *testing.T) {
	t.Parallel()
	requireOCRFS(t)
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	digest, bundle, image := strings.Repeat("b", 64), strings.Repeat("c", 64), []byte("invented")
	calls := 0
	provider := func(ctx context.Context, _ []byte) (string, error) {
		calls++
		if opErr := recordSend(ctx, "oauth", "", "", now, true); opErr != nil {
			return "", opErr
		}
		if opErr := testPaidSend(ctx, "vision", "terms", digest, now); opErr != nil {
			return "", opErr
		}
		markDelivery(ctx, "vision")
		return "invented reading", nil
	}
	if _, runErr := runVision(context.Background(), l, cap, 2, "terms", digest, bundle, [][]byte{image}, func() time.Time { return now }, provider); runErr != nil {
		t.Fatal(runErr)
	}
	attempts, err := l.attempts()
	if err != nil {
		t.Fatal(err)
	}
	var id, reading string
	for key, attempt := range attempts {
		if attempt.record.Kind == "vision" {
			id, reading = key, attempt.reading
		}
	}
	path := filepath.Join(work, "ocr", "pages", reading+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if opErr := l.Close(); opErr != nil {
		t.Fatal(opErr)
	}
	if opErr := os.Rename(path, filepath.Join(work, "ocr", "pages", "renamed.json")); opErr != nil {
		t.Fatal(opErr)
	}
	l, err = openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	attempts, err = l.attempts()
	if err != nil || attempts[id].state != stateDamaged {
		t.Fatalf("missing page not damaged: %v", err)
	}
	if _, retryErr := runVision(context.Background(), l, cap, 2, "terms", digest, bundle, [][]byte{image}, func() time.Time { return now }, provider); retryErr == nil || calls != 1 {
		t.Fatal("retried damaged page without approval")
	}
	if testErr := l.supersede(id, now); testErr != nil {
		t.Fatal(testErr)
	}
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, retryErr := runVision(context.Background(), l, cap, 2, "terms", digest, bundle, [][]byte{image}, func() time.Time { return now }, provider); retryErr == nil || calls != 1 {
		t.Fatal("supersession lost retry requirement on reopen")
	}
	if _, err := runVision(context.Background(), l, cap, 2, "terms", digest, bundle, [][]byte{image}, func() time.Time { return now }, provider, true); err != nil || calls != 2 {
		t.Fatalf("damaged page retry: %v", err)
	}
	if opErr := os.WriteFile(path, data, 0600); opErr != nil {
		t.Fatal(opErr)
	}
	if _, err := runVision(context.Background(), l, cap, 2, "terms", digest, bundle, [][]byte{image}, func() time.Time { return now }, nil); err != nil {
		t.Fatalf("restored superseded page blocked result: %v", err)
	}
}

func TestLedger_RebuildsReservedSpaceForUncertainAttempt(t *testing.T) {
	requireOCRFS(t)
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	l.registry = testCapRegistry(cap)
	ctx := withLedgerScope(context.Background(), l, cap, "")
	if opErr := recordSend(ctx, "oauth", "", "", now, true); opErr != nil {
		t.Fatal(opErr)
	}
	info, err := l.file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	limit := info.Size() + attemptLedgerReserve + 1024
	l.sizeLimit = limit
	id, err := l.begin("vision", cap, "terms", strings.Repeat("b", 64), now, 4_640_000, pageIdentity{Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if opErr := l.Close(); opErr != nil {
		t.Fatal(opErr)
	}
	l, err = openLedgerAt(managed, work, now.Add(11*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	l.sizeLimit = limit
	ctx = withLedgerScope(context.Background(), l, cap, "")
	refused := false
	for range 20 {
		if err := recordSend(ctx, "oauth", "", "", now.Add(11*time.Minute), true); err != nil {
			refused = true
			break
		}
	}
	if !refused {
		t.Fatal("reopened ledger allowed reserved space to be consumed")
	}
	if opErr := l.abandon(id, now.Add(11*time.Minute)); opErr != nil {
		t.Fatal(opErr)
	}
	if err := recordSend(ctx, "oauth", "", "", now.Add(11*time.Minute), true); err != nil {
		t.Fatal("abandon did not release reserved bytes:", err)
	}
}

func TestVisionLedger_RecordsFailureOrUncertain(t *testing.T) {
	t.Parallel()
	requireOCRFS(t)
	cases := []struct {
		name    string
		failure error
		state   attemptState
	}{
		{"provider", visionFailure{kind: "provider_error"}, stateFailed},
		{"invalid", visionFailure{kind: "invalid_result"}, stateFailed},
		{"lost", errors.New("invented lost response"), stateUncertain},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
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
			l, err := openLedgerAt(managed, work, now)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
			digest := strings.Repeat("b", 64)
			provider := func(ctx context.Context, _ []byte) (string, error) {
				if testErr := recordSend(ctx, "oauth", "", "", now, true); testErr != nil {
					return "", testErr
				}
				if testErr := testPaidSend(ctx, "vision", "terms", digest, now); testErr != nil {
					return "", testErr
				}
				markDelivery(ctx, "vision")
				return "", tc.failure
			}
			if _, testErr := runVision(context.Background(), l, cap, 2, "terms", digest, strings.Repeat("c", 64), [][]byte{[]byte("invented")}, func() time.Time { return now }, provider); testErr == nil {
				t.Fatal("accepted failure")
			}
			attempts, replayErr := l.attempts()
			if replayErr != nil {
				t.Fatal(replayErr)
			}
			for _, attempt := range attempts {
				if attempt.state != tc.state {
					t.Fatalf("state=%s want=%s", attempt.state, tc.state)
				}
			}
			retryCalls := 0
			retry := func(ctx context.Context, _ []byte) (string, error) {
				retryCalls++
				if err := recordSend(ctx, "oauth", "", "", now, true); err != nil {
					return "", err
				}
				if err := testPaidSend(ctx, "vision", "terms", digest, now); err != nil {
					return "", err
				}
				markDelivery(ctx, "vision")
				return "invented reading", nil
			}
			if _, retryErr := runVision(context.Background(), l, cap, 2, "terms", digest, strings.Repeat("c", 64), [][]byte{[]byte("invented")}, func() time.Time { return now }, retry); retryErr == nil || retryCalls != 0 {
				t.Fatal("retried without approval or while uncertain")
			}
			_, retryErr := runVision(context.Background(), l, cap, 2, "terms", digest, strings.Repeat("c", 64), [][]byte{[]byte("invented")}, func() time.Time { return now }, retry, true)
			if tc.state == stateFailed && (retryErr != nil || retryCalls != 1) {
				t.Fatalf("failed retry: %v", retryErr)
			}
			if tc.state == stateUncertain && (retryErr == nil || retryCalls != 0) {
				t.Fatal("retried uncertain attempt")
			}
		})
	}
}

func TestLedgerReservation_CoversEscapedTerminalSequence(t *testing.T) {
	escaped := strings.Repeat("\x01", 256)
	id, hash := strings.Repeat("a", 32), strings.Repeat("b", 64)
	base := ledgerRecord{RunID: id, Sequence: ^uint64(0), Previous: hash, At: "9999-12-31T23:59:59.999999999Z"}
	send := base
	send.Kind = "send"
	send.ID = id
	send.Parent = id
	send.Operation = "checker"
	send.Code = escaped
	send.Version = escaped
	send.PDF = hash
	send.TermsID = escaped
	send.TermsDigest = hash
	send.CheckKey = hash
	send.InputDigest = hash
	send.PreflightID = id
	approval := base
	approval.Kind = "body_approved"
	approval.Parent = id
	approval.TermsDigest = hash
	anchor := base
	anchor.Kind = "evidence"
	anchor.ID = id
	anchor.Evidence = hash
	uncertain := base
	uncertain.Kind = "uncertain"
	uncertain.ID = id
	complete := base
	complete.Kind = "complete"
	complete.ID = id
	complete.Evidence = hash
	complete.Failure = "invalid_result"
	complete.Cost = 1<<63 - 1
	complete.Input = 1<<63 - 1
	complete.Output = 1<<63 - 1
	abandon := base
	abandon.Kind = "abandon"
	abandon.ID = id
	abandon.Account = escaped
	var total int64
	for _, record := range []ledgerRecord{send, approval, anchor, uncertain, complete, abandon} {
		data, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		total += int64(len(data) + 1)
	}
	if total > attemptLedgerReserve {
		t.Fatalf("terminal sequence needs %d bytes; reserved %d", total, attemptLedgerReserve)
	}
}

func TestLedgerOpen_RecoversUnapprovedFreePreflightOnce(t *testing.T) {
	requireOCRFS(t)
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
	l, err := openLedgerAt(managed, work, now)
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	ctx := withCheckerScope(context.Background(), l, cap, "", strings.Repeat("b", 64), strings.Repeat("c", 64))
	if testErr := recordSend(ctx, "preflight", "terms", strings.Repeat("d", 64), now, true); testErr != nil {
		t.Fatal(testErr)
	}
	sendID := ctx.Value(ledgerScopeKey{}).(*ledgerScope).sendID
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedgerAt(managed, work, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	last := l.records[len(l.records)-1]
	if last.Kind != "not_sent" || last.Parent != sendID || last.ID != "" {
		t.Fatal("unapproved preflight not recovered")
	}
	count := len(l.records)
	if testErr := l.Close(); testErr != nil {
		t.Fatal(testErr)
	}
	l, err = openLedgerAt(managed, work, now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if len(l.records) != count {
		t.Fatal("recovered same preflight twice")
	}
}
