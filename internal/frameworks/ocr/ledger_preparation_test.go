package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"strings"
	"testing"
)

func TestLedgerReplay_OAuthBeforeVisionDebit(t *testing.T) {
	at := "2026-12-01T00:00:00Z"
	pdf := strings.Repeat("a", 64)
	records := []ledgerRecord{{Kind: "init"}, {Kind: "send", RunID: strings.Repeat("f", 32), ID: strings.Repeat("1", 32), Operation: "oauth", Code: "example", Version: "2025", PDF: pdf, At: at}, {Kind: "vision", RunID: strings.Repeat("f", 32), ID: strings.Repeat("2", 32), Code: "example", Version: "2025", PDF: pdf, TermsID: "terms", TermsDigest: strings.Repeat("b", 64), At: at, Units: 1, Bundle: strings.Repeat("c", 64), Page: 1, Image: strings.Repeat("d", 64)}}
	attempts, err := replayLedger(records)
	if err != nil {
		t.Fatal(err)
	}
	if attempts[strings.Repeat("2", 32)].state != stateInFlight {
		t.Fatal("debit did not enter in-flight state")
	}
}

func TestCheckerLedger_PreparationFailureHasNoDebit(t *testing.T) {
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
	l, err := openLedger(managed, work)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	terms := strings.Repeat("b", 64)
	key := fakeCheckerKey(terms)
	pages := []Page{{Image: []byte("invented"), Text: "invented"}}
	receipt, err := makeCountReceipt(l, cap, pages, key, 123)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = runChecker(context.Background(), l, cap, pages, receipt, key, "terms", terms, 4_640_000, false, func() time.Time { return now }, func(context.Context, []Page) ([]byte, ClaudeUsage, error) {
		return nil, ClaudeUsage{}, errors.New("preparation failed")
	})
	if err == nil {
		t.Fatal("accepted preparation failure")
	}
	for _, record := range l.records {
		if record.Kind == "claude" {
			t.Fatal("preparation failure created debit")
		}
	}
}

func testBegin(l *ledger, kind string, cap registry.OCRCap, termsID, termsDigest string, now time.Time, maxUSD int64, identities ...pageIdentity) (string, error) {
	if len(identities) == 1 {
		identities[0].RetryAllowed = true
	}
	l.registry = testCapRegistry(cap)
	ctx := withLedgerScope(context.Background(), l, cap, "")
	operation := "oauth"
	if kind == "claude" {
		if len(identities) != 1 {
			return "", errors.New("missing identity")
		}
		ctx = withCheckerScope(context.Background(), l, cap, "", identities[0].CheckKey, identities[0].InputDigest)
		operation = "preflight"
	}
	sendID, sendDigest := termsID, termsDigest
	if kind == "vision" {
		sendID, sendDigest = "", ""
	}
	if operation == "preflight" {
		if err := testRecordPreflight(ctx, sendID, sendDigest, now); err != nil {
			return "", err
		}
		identities[0].PreflightID = ctx.Value(ledgerScopeKey{}).(*ledgerScope).preflightID
	} else if err := recordSend(ctx, operation, sendID, sendDigest, now, true); err != nil {
		return "", err
	}
	return l.begin(kind, cap, termsID, termsDigest, now, maxUSD, identities...)
}

func TestLedgerReplay_RequiresPreparation(t *testing.T) {
	run := strings.Repeat("f", 32)
	at := "2026-12-01T00:00:00Z"
	pdf, terms, key, input := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	oauth := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "oauth", Code: "example", Version: "2025", PDF: pdf, At: at}
	vision := ledgerRecord{Kind: "vision", RunID: run, ID: strings.Repeat("2", 32), Code: "example", Version: "2025", PDF: pdf, TermsID: "terms", TermsDigest: terms, At: at, Units: 1, Bundle: key, Page: 1, Image: input}
	preflight := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("3", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: pdf, TermsID: "terms", TermsDigest: terms, CheckKey: key, InputDigest: input, At: at}
	checker := ledgerRecord{Kind: "claude", RunID: run, ID: strings.Repeat("4", 32), Code: "example", Version: "2025", PDF: pdf, TermsID: "terms", TermsDigest: terms, CheckKey: key, InputDigest: input, At: at, Reserved: claudeReservation}
	paid := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("5", 32), Operation: "vision", Code: "example", Version: "2025", PDF: pdf, TermsID: "terms", TermsDigest: terms, At: at}
	checker.PreflightID = preflight.ID
	approval := ledgerRecord{Kind: "body_approved", RunID: run, Parent: preflight.ID, TermsDigest: terms, At: at}
	ok := ledgerRecord{Kind: "preflight_ok", RunID: run, Parent: preflight.ID, At: at}
	lateApproval := approval
	lateApproval.At = "2026-12-01T00:00:02Z"
	earlySuccess := ok
	earlySuccess.At = "2026-12-01T00:00:01Z"
	cancelled := ledgerRecord{Kind: "not_sent", RunID: run, ID: checker.ID, At: at}
	second := checker
	second.ID = strings.Repeat("6", 32)
	otherRun := vision
	otherRun.RunID = strings.Repeat("e", 32)
	wrongInput := checker
	wrongInput.InputDigest = strings.Repeat("e", 64)
	cases := map[string][]ledgerRecord{
		"paid without debit":        {paid},
		"vision without oauth":      {vision},
		"oauth in another run":      {oauth, otherRun},
		"mismatched preflight":      {preflight, wrongInput},
		"checker without preflight": {checker},
		"unconfirmed preflight":     {preflight, checker},
		"success before approval":   {preflight, lateApproval, earlySuccess},
		"preflight consumed twice":  {preflight, approval, ok, checker, cancelled, second},
	}
	for name, records := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := replayLedger(append([]ledgerRecord{{Kind: "init"}}, records...)); err == nil {
				t.Fatal("accepted invalid preparation sequence")
			}
		})
	}
	vision2 := vision
	vision2.ID = strings.Repeat("7", 32)
	vision2.Page = 2
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, oauth, vision, vision2}); err != nil {
		t.Fatalf("OAuth reuse: %v", err)
	}
}

func testRecordPreflight(ctx context.Context, termsID, termsDigest string, now time.Time) error {
	if err := recordSend(ctx, "preflight", termsID, termsDigest, now, true); err != nil {
		return err
	}
	client := &Client{requireAudit: true, now: func() time.Time { return now }}
	if err := client.recordBodyApproval(ctx); err != nil {
		return err
	}
	return recordPreflightOK(ctx, now, true)
}

func testPaidSend(ctx context.Context, operation, termsID, termsDigest string, now time.Time) error {
	scope := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if scope.ledger.registry == nil {
		scope.ledger.registry = testCapRegistry(scope.cap)
	}
	if err := recordSend(ctx, operation, termsID, termsDigest, now, true); err != nil {
		return err
	}
	client := &Client{requireAudit: true, now: func() time.Time { return now }}
	return client.recordBodyApproval(ctx)
}

func TestLedgerReplay_RecoveryCannotContradictApproval(t *testing.T) {
	run, other, at := strings.Repeat("a", 32), strings.Repeat("b", 32), "2026-12-01T00:00:00Z"
	pdf, digest, key, input := strings.Repeat("c", 64), strings.Repeat("d", 64), strings.Repeat("e", 64), strings.Repeat("f", 64)
	preflight := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: pdf, TermsID: "terms", TermsDigest: digest, CheckKey: key, InputDigest: input, At: at}
	approved := ledgerRecord{Kind: "body_approved", RunID: run, Parent: preflight.ID, TermsDigest: digest, At: at}
	ok := ledgerRecord{Kind: "preflight_ok", RunID: run, Parent: preflight.ID, At: at}
	cross := ledgerRecord{Kind: "not_sent", RunID: other, Parent: preflight.ID, At: at}
	same := cross
	same.RunID = run
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, preflight, approved, cross}); err == nil {
		t.Fatal("cross-run recovery contradicted body approval")
	}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, preflight, approved, ok, same}); err == nil {
		t.Fatal("closed a successful preflight")
	}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, preflight, cross}); err != nil {
		t.Fatalf("rejected proven unsent recovery: %v", err)
	}
}

func TestLedgerReplay_OpenAIBodylessPreflight(t *testing.T) {
	run := strings.Repeat("a", 32)
	at := "2026-12-01T00:00:00Z"
	preflight := ledgerRecord{Kind: "send", RunID: run, ID: strings.Repeat("1", 32), Operation: "preflight", Code: "example", Version: "2025", PDF: strings.Repeat("b", 64), TermsID: "openai-api-standard-2026-11-29", TermsDigest: strings.Repeat("c", 64), CheckKey: strings.Repeat("d", 64), InputDigest: strings.Repeat("e", 64), At: at}
	ok := ledgerRecord{Kind: "preflight_ok", RunID: run, Parent: preflight.ID, At: at}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, preflight, ok}); err != nil {
		t.Fatalf("bodyless OpenAI preflight: %v", err)
	}
	unsent := ledgerRecord{Kind: "not_sent", RunID: run, Parent: preflight.ID, At: at}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, preflight, unsent}); err == nil {
		t.Fatal("accepted unsent recovery for bodyless OpenAI preflight")
	}
	approval := ledgerRecord{Kind: "body_approved", RunID: run, Parent: preflight.ID, TermsDigest: preflight.TermsDigest, At: at}
	if _, err := replayLedger([]ledgerRecord{{Kind: "init"}, preflight, approval}); err == nil {
		t.Fatal("accepted body approval for bodyless OpenAI preflight")
	}
}
