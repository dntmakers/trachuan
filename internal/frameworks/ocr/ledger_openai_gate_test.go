package ocr

import (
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

func TestOpenAISend_ApprovalWriteFailure(t *testing.T) {
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 0, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
		t.Fatalf("prepare: %v", err)
	}
	visionKey := filepath.Base(onlyVisionBundle(t, work))
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	l.registry = reg
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := loadCheckPages(work, visionKey, vision)
	if err != nil {
		t.Fatal(err)
	}
	a := activationFixture(t)
	a.PageCount = int64(len(pages))
	activation, err := writeOpenAIActivation(work, a)
	if err != nil {
		t.Fatal(err)
	}
	termsBytes, err := json.Marshal(reg.OCRProviderTerms[openAITermsID])
	if err != nil {
		t.Fatal(err)
	}
	key := checkerKey{VisionManifest: hashLine(vision.Manifest), Recipe: a.RecipeSHA256, Terms: hashLine(termsBytes)}
	debit, err := makeOpenAIDebit(work, pages, key, activation)
	if err != nil {
		t.Fatal(err)
	}
	client.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
	}

	delivered := 0
	client.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			return &http.Response{StatusCode: 200, Header: http.Header{"Openai-Organization": []string{"org"}}, Body: io.NopCloser(strings.NewReader(`{"id":"gpt-6-astra"}`)), Request: r}, nil
		}
		original := syncFile
		syncFile = func(f *os.File) error {
			if f == l.file {
				return errors.New("synthetic approval sync failure")
			}
			return original(f)
		}
		defer func() { syncFile = original }()
		b, readErr := io.ReadAll(r.Body)
		delivered += len(b)
		if readErr == nil {
			t.Error("expected approval write failure")
		}
		return nil, errors.New("synthetic transport failure")
	})}
	ctx := withCheckerScope(context.Background(), l, cap, "", debit.CheckKey, debit.InputDigest)
	if err = client.openaiPreflight(ctx, "synthetic"); err != nil {
		t.Fatal(err)
	}
	identity := pageIdentity{CheckKey: debit.CheckKey, InputDigest: debit.InputDigest, PreflightID: ctx.Value(ledgerScopeKey{}).(*ledgerScope).preflightID, OpenAIKey: key, OpenAIVisionKey: visionKey, OpenAIDebit: debit}
	id, err := l.begin("openai", cap, openAITermsID, key.Terms, *now, 4640000, identity)
	if err != nil {
		t.Fatal(err)
	}
	ctx.Value(ledgerScopeKey{}).(*ledgerScope).parent = id
	if err = client.openaiSend(ctx, "synthetic", pages); err == nil {
		t.Fatal("accepted failed approval")
	}
	if delivered != 0 {
		t.Fatalf("delivered %d bytes after failed approval", delivered)
	}
}

func TestOpenAISend_ApprovalDurableBeforeBody(t *testing.T) {
	t.Parallel()
	for _, incomplete := range []bool{false, true} {
		t.Run(map[bool]string{false: "lost", true: "incomplete"}[incomplete], func(t *testing.T) {
			testOpenAILostResponse(t, incomplete)
		})
	}
}

func testOpenAILostResponse(t *testing.T, incomplete bool) {
	t.Helper()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 0, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
		t.Fatalf("prepare: %v", err)
	}
	visionKey := filepath.Base(onlyVisionBundle(t, work))
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	l.registry = reg
	vision, err := readBundle(work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := loadCheckPages(work, visionKey, vision)
	if err != nil {
		t.Fatal(err)
	}
	a := activationFixture(t)
	a.PageCount = int64(len(pages))
	activation, err := writeOpenAIActivation(work, a)
	if err != nil {
		t.Fatal(err)
	}
	termsBytes, err := json.Marshal(reg.OCRProviderTerms[openAITermsID])
	if err != nil {
		t.Fatal(err)
	}
	key := checkerKey{VisionManifest: hashLine(vision.Manifest), Recipe: a.RecipeSHA256, Terms: hashLine(termsBytes)}
	debit, err := makeOpenAIDebit(work, pages, key, activation)
	if err != nil {
		t.Fatal(err)
	}
	client.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
	}

	delivered := 0
	client.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			return &http.Response{StatusCode: 200, Header: http.Header{"Openai-Organization": []string{"org"}}, Body: io.NopCloser(strings.NewReader(`{"id":"gpt-6-astra"}`)), Request: r}, nil
		}
		first := make([]byte, 1)
		n, readErr := r.Body.Read(first)
		if n != 1 || readErr != nil {
			t.Fatalf("first read: %d %v", n, readErr)
		}
		if len(l.records) < 2 || l.records[len(l.records)-1].Kind != "body_approved" || l.records[len(l.records)-1].Parent != l.records[len(l.records)-2].ID {
			t.Fatal("missing durable approval")
		}
		if verifyErr := l.verifyState(l.head, len(l.records), l.head, uint64(len(l.records)-1)); verifyErr != nil {
			t.Fatalf("approval checkpoint: %v", verifyErr)
		}
		b, readErr := io.ReadAll(r.Body)
		delivered += n + len(b)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if incomplete {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{")), ContentLength: 2, Request: r}, nil
		}
		return nil, errors.New("lost response")
	})}
	ctx := withCheckerScope(context.Background(), l, cap, "", debit.CheckKey, debit.InputDigest)
	if err = client.openaiPreflight(ctx, "synthetic"); err != nil {
		t.Fatal(err)
	}
	identity := pageIdentity{CheckKey: debit.CheckKey, InputDigest: debit.InputDigest, PreflightID: ctx.Value(ledgerScopeKey{}).(*ledgerScope).preflightID, OpenAIKey: key, OpenAIVisionKey: visionKey, OpenAIDebit: debit}
	id, err := l.begin("openai", cap, openAITermsID, key.Terms, *now, 4640000, identity)
	if err != nil {
		t.Fatal(err)
	}
	ctx.Value(ledgerScopeKey{}).(*ledgerScope).parent = id
	_ = client.openaiSend(ctx, "synthetic", pages)
	if delivered == 0 {
		t.Fatal("body was not delivered")
	}
	attempts, err := l.attempts()
	if err != nil || attempts[id].state != stateUncertain || attempts[id].cost != debit.Reserved {
		t.Fatalf("lost response state: %+v, %v", attempts[id], err)
	}
}
