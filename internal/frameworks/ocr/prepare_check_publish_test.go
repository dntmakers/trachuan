package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrepareCheck_ResumesBeforePublication(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	fake := &fakeCheckTransport{}
	client.http.Transport = fake
	images := prepareVisionImages(t)
	clock := func() time.Time { return *now }
	if err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 0, false, clock, client); err == nil {
		t.Fatal("expected reservation refusal")
	}
	visionKey := filepath.Base(onlyVisionBundle(t, work))
	l, err := openLedgerWithContext(context.Background(), managed, work, clock)
	if err != nil {
		t.Fatal(err)
	}
	l.registry = reg
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	terms, err := json.Marshal(reg.OCRProviderTerms[claudeTermsID])
	if err != nil {
		t.Fatal(err)
	}
	_, recipe, err := encodeCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	key := checkerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipe, Terms: hashLine(terms)}
	if _, err = prepareMissingCheck(context.Background(), l, visionKey, vision, reg, cap, key, 2, 4640000, false, clock, client); err != nil {
		t.Fatal(err)
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	before := fake.vision + fake.preflight + fake.count + fake.checker
	if err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, clock, client); err != nil {
		t.Fatal(err)
	}
	if fake.vision+fake.preflight+fake.count+fake.checker != before {
		t.Fatal("resume sent requests")
	}
}

func TestPrepareCheck_RepairsFromPaidEvidence(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	fake := &fakeCheckTransport{}
	client.http.Transport = fake
	images := prepareVisionImages(t)
	run := func() error {
		return prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "check"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("check bundles: %v %v", entries, err)
	}
	key := entries[0].Name()
	calls, err := os.ReadDir(filepath.Join(work, "ocr", "calls"))
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls: %v %v", calls, err)
	}
	paid, err := os.ReadFile(filepath.Join(work, "ocr", "calls", calls[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	published, err := os.ReadFile(filepath.Join(work, "ocr", "check", key, "check.json"))
	if err != nil || !bytes.Equal(paid, published) {
		t.Fatalf("published evidence mismatch: %v", err)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = proofCheck(l, filepath.Base(onlyVisionBundle(t, work)), key, reg.OCRProviderTerms); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(work, "ocr", "check", key, "manifest.json")
	manifestBefore, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = recordSend(withLedgerScope(context.Background(), l, cap, ""), "oauth", "", "", *now, true); err != nil {
		t.Fatal(err)
	}
	ledgerLength := len(l.records)
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	before := fake.vision + fake.preflight + fake.count + fake.checker
	path := filepath.Join(work, "ocr", "check", key, "check.json")
	if err = os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = run(); err != nil {
		t.Fatal(err)
	}
	if fake.vision+fake.preflight+fake.count+fake.checker != before {
		t.Fatal("repair sent requests")
	}
	manifestAfter, err := os.ReadFile(manifestPath)
	if err != nil || !bytes.Equal(manifestBefore, manifestAfter) {
		t.Fatalf("checker repair changed manifest: %v", err)
	}
	l, err = openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	if len(l.records) != ledgerLength {
		t.Fatal("repair changed ledger")
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	if err = run(); err != nil {
		t.Fatal(err)
	}
	if fake.vision+fake.preflight+fake.count+fake.checker != before {
		t.Fatal("reuse sent requests")
	}
}

func TestPrepareCheck_BrokenEvidenceRetiresNothing(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	fake := &fakeCheckTransport{}
	client.http.Transport = fake
	images := prepareVisionImages(t)
	run := func() error {
		return prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	checks, err := os.ReadDir(filepath.Join(work, "ocr", "check"))
	if err != nil || len(checks) != 1 {
		t.Fatalf("checks: %v %v", checks, err)
	}
	path := filepath.Join(work, "ocr", "check", checks[0].Name())
	calls, err := os.ReadDir(filepath.Join(work, "ocr", "calls"))
	if err != nil || len(calls) != 1 {
		t.Fatalf("calls: %v %v", calls, err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "calls", calls[0].Name()), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, "check.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	before := fake.vision + fake.preflight + fake.count + fake.checker
	if err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, true, func() time.Time { return *now }, client); err == nil || !strings.Contains(err.Error(), "evidence") {
		t.Fatalf("broken evidence diagnostic: %v", err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatalf("retired bundle with broken evidence: %v", err)
	}
	retired, err := os.ReadDir(filepath.Join(work, "ocr", "retired"))
	if err != nil || len(retired) != 0 {
		t.Fatalf("retirement: %v %v", retired, err)
	}
	if fake.vision+fake.preflight+fake.count+fake.checker != before {
		t.Fatal("broken evidence sent requests")
	}
}

func TestPrepareVision_RepairPreservesCheckerBinding(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	fake := &fakeCheckTransport{}
	client.http.Transport = fake
	images := prepareVisionImages(t)
	run := func() error {
		return prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 10000000, false, func() time.Time { return *now }, client)
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	path := onlyVisionBundle(t, work)
	manifestPath := filepath.Join(path, "manifest.json")
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	calls := fake.vision + fake.preflight + fake.count + fake.checker
	if err = os.WriteFile(filepath.Join(path, "pages.jsonl"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = run(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("vision repair changed manifest")
	}
	if fake.vision+fake.preflight+fake.count+fake.checker != calls {
		t.Fatal("vision repair sent requests")
	}
}

func TestPrepareVision_RepairKeepsUncertainChecker(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	cap.ClaudeUSD = "10.00"
	reg.OCRCaps[0] = cap
	fake := &fakeCheckTransport{}
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/messages" {
			fake.checker++
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				return nil, err
			}
			return nil, errors.New("connection lost")
		}
		return fake.RoundTrip(r)
	})
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 10000000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err == nil || fake.checker != 1 {
		t.Fatalf("initial checker: calls=%d error=%v", fake.checker, err)
	}
	path := onlyVisionBundle(t, work)
	before, err := os.ReadFile(filepath.Join(path, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	var key string
	for _, record := range l.records {
		if record.Kind == "claude" {
			key = record.CheckKey
		}
	}
	attempts, err := l.attempts()
	if err != nil {
		t.Fatal(err)
	}
	uncertain := false
	for _, attempt := range attempts {
		if attempt.record.Kind == "claude" && attempt.state == stateUncertain {
			uncertain = true
		}
	}
	if !uncertain || key == "" {
		t.Fatal("missing uncertain checker attempt")
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, "pages.jsonl"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := fake.vision + fake.preflight + fake.count + fake.checker
	for _, retry := range []bool{false, true} {
		if err = run(retry); err == nil {
			t.Fatal("accepted uncertain attempt")
		}
		if fake.vision+fake.preflight+fake.count+fake.checker != calls {
			t.Fatal("uncertain attempt sent requests")
		}
	}
	after, err := os.ReadFile(filepath.Join(path, "manifest.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("vision manifest changed: %v", err)
	}
	l, err = openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	for _, record := range l.records {
		if record.Kind == "claude" && record.CheckKey != key {
			t.Fatal("checker key changed")
		}
	}
}
