package ocr

import (
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func testCapRegistry(cap registry.OCRCap) *registry.Registry {
	return &registry.Registry{ParserTable: parse.Default(), OCRCaps: []registry.OCRCap{cap}, Frameworks: []registry.Framework{{Code: cap.Code, Version: cap.Version, Files: []registry.File{{SHA256: cap.SourceSHA256, Format: "pdf"}}}}}
}

func fakeCheckerKey(terms string) checkerKey {
	return checkerKey{VisionManifest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Recipe: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Terms: terms}
}

func TestCheckerKey_BindsAllBundleInputs(t *testing.T) {
	a := checkerKey{VisionManifest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Recipe: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Terms: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"}
	first, err := a.digest()
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []checkerKey{{VisionManifest: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", Recipe: a.Recipe, Terms: a.Terms}, {VisionManifest: a.VisionManifest, Recipe: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", Terms: a.Terms}, {VisionManifest: a.VisionManifest, Recipe: a.Recipe, Terms: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"}} {
		got, err := other.digest()
		if err != nil || got == first {
			t.Fatalf("key=%v digest=%q error=%v", other, got, err)
		}
	}
	if _, testErr := (checkerKey{}).digest(); testErr == nil {
		t.Fatal("accepted invalid bundle key")
	}
}

func TestCheckerBudget_CrossProvider(t *testing.T) {
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	l := &ledger{registry: testCapRegistry(cap)}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	attempts := map[string]ledgerAttempt{"claude": {record: ledgerRecord{Kind: "claude", Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256}, cost: 3_000_000}}
	if err := l.checkDebitBudget("openai", cap, now, 4_640_000, pageIdentity{Reserved: 1_640_001}, attempts); err == nil {
		t.Fatal("accepted OpenAI reserve above shared cap")
	}
	if err := l.checkDebitBudget("openai", cap, now, 4_640_000, pageIdentity{Reserved: 1_640_000}, attempts); err != nil {
		t.Fatalf("refused OpenAI reserve within shared cap: %v", err)
	}
}

func TestCheckerBudget_VisionIgnoresCheckerSpend(t *testing.T) {
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	l := &ledger{registry: testCapRegistry(cap)}
	attempts := map[string]ledgerAttempt{"checker": {record: ledgerRecord{Kind: "claude", Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256}, cost: 1}}
	if err := l.checkDebitBudget("vision", cap, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), 0, pageIdentity{}, attempts); err != nil {
		t.Fatalf("Vision debit blocked by checker spend: %v", err)
	}
}
