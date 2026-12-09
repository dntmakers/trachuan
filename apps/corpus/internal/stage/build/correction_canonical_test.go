package build

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/source"
)

func TestCorrections_CanonicalSequenceGolden(t *testing.T) {
	one := []byte("- key: a\n  number: A\n  set: {eff_from: '2099-02-01', eff_to: '2099-06-01'}\n  reason: why\n  evidence:\n    - {fields: [eff_to], key: b, anchor: dieu-2/khoan-2, quote: end}\n    - {fields: [eff_from], anchor: dieu-2, quote: start}\n  reviewed: '2099-01-01'\n")
	two := []byte("- reviewed: '2099-01-01'\n  evidence:\n    - {quote: start, anchor: dieu-2, fields: [eff_from]}\n    - {quote: end, anchor: dieu-2/khoan-2, key: b, fields: [eff_to]}\n  reason: why\n  set: {eff_to: '2099-06-01', eff_from: '2099-02-01'}\n  number: A\n  key: a\n")
	const want = `[{"key":"a","number":"A","set":{"eff_from":"2099-02-01","eff_to":"2099-06-01"},"reason":"why","evidence":[{"fields":["eff_from"],"anchor":"dieu-2","quote":"start"},{"fields":["eff_to"],"key":"b","anchor":"dieu-2/khoan-2","quote":"end"}],"reviewed":"2099-01-01"}]`
	for _, data := range [][]byte{one, two} {
		entries, err := source.ParseCorrections(data)
		if err != nil {
			t.Fatal(err)
		}
		got, err := canonicalCorrections(entries)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("canonical = %s", got)
		}
	}
	legacy, err := source.ParseCorrections([]byte("- {key: a, number: A, set: {eff_from: '2099-02-01'}, reason: why, evidence: {anchor: dieu-2, quote: start}, reviewed: '2099-01-01'}\n"))
	if err != nil {
		t.Fatal(err)
	}
	converted, err := source.ParseCorrections([]byte("- {key: a, number: A, set: {eff_from: '2099-02-01'}, reason: why, evidence: [{fields: [eff_from], anchor: dieu-2, quote: start}], reviewed: '2099-01-01'}\n"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := canonicalCorrections(legacy)
	if err != nil {
		t.Fatal(err)
	}
	b, err := canonicalCorrections(converted)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, b) {
		t.Fatal("converting to the sequence form kept the legacy bytes")
	}
}

type legacyCanonicalEvidence struct {
	Key    string `json:"key,omitempty"`
	Anchor string `json:"anchor,omitempty"`
	URL    string `json:"url,omitempty"`
	Quote  string `json:"quote"`
}

type legacyCanonicalCorrection struct {
	Key      string                  `json:"key"`
	Number   string                  `json:"number"`
	Set      canonicalCorrectionSet  `json:"set"`
	Eligible *bool                   `json:"eligible,omitempty"`
	Hold     bool                    `json:"hold,omitempty"`
	Reason   string                  `json:"reason"`
	Evidence legacyCanonicalEvidence `json:"evidence"`
	Reviewed string                  `json:"reviewed"`
}

func TestCorrections_LegacyCanonicalBytesUnchanged(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "sources", "vn-corrections.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := source.ParseCorrections(data)
	if err != nil {
		t.Fatal(err)
	}
	synthetic, err := source.ParseCorrections([]byte("- {key: zz1, number: Z1, eligible: false, reason: why, evidence: {url: 'https://example.org/law', quote: external}, reviewed: '2099-01-01'}\n- {key: zz2, number: Z2, hold: true, reason: why, evidence: {key: other, anchor: dieu-1, quote: other}, reviewed: '2099-01-01'}\n"))
	if err != nil {
		t.Fatal(err)
	}
	var entries []source.Correction
	for _, entry := range append(parsed, synthetic...) {
		if entry.Evidence.Sequence == nil {
			entries = append(entries, entry)
		}
	}
	got, err := canonicalCorrections(entries)
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Key < entries[j].Key })
	legacy := make([]legacyCanonicalCorrection, 0, len(entries))
	for _, e := range entries {
		legacy = append(legacy, legacyCanonicalCorrection{Key: e.Key, Number: e.Number, Set: canonicalCorrectionSet{e.Set.StatusClass, e.Set.EffFrom, e.Set.EffTo}, Eligible: e.Eligible, Hold: e.Hold, Reason: e.Reason, Evidence: legacyCanonicalEvidence{e.Evidence.Key, e.Evidence.Anchor, e.Evidence.URL, e.Evidence.Quote}, Reviewed: e.Reviewed})
	}
	want, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("legacy canonical correction bytes changed")
	}
}

func TestValidityReview_EvidenceRoundTrip(t *testing.T) {
	sequence := twoSourceCorrection()
	from := "2099-02-01"
	external := source.Correction{Key: "c", Number: "C", Set: source.CorrectionSet{EffFrom: &from}, Reason: "why", Reviewed: "2099-01-01", Evidence: source.CorrectionEvidence{URL: "https://example.org/law", Quote: "external text"}}
	partial := source.Correction{Key: "d", Number: "D", Evidence: source.CorrectionEvidence{Anchor: "dieu-1", Quote: "article text"}}
	reviews := []validityReview{
		{kind: "correction_external", key: "a", proposed: &sequence},
		{kind: "correction_external", key: "c", proposed: &external},
		{kind: "parsed_text_article", key: "d", proposed: &partial},
		{kind: "replaces_unverified", key: "e", proposed: &source.Correction{Key: "e", Number: "E"}},
	}
	data, err := encodeValidityReview(reviews)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		`"evidence":[{"fields":["eff_from"],"anchor":"dieu-2","quote":"start quote"},{"fields":["eff_to"],"key":"b","anchor":"dieu-2/khoan-2","quote":"end quote"}]`,
		`"evidence":{"url":"https://example.org/law","quote":"external text"}`,
		`"evidence":{"anchor":"dieu-1","quote":"article text"}`,
		`"evidence":{"quote":""}`,
	} {
		if !strings.Contains(string(data), fragment) {
			t.Fatalf("review %s lacks %s", data, fragment)
		}
	}
	var typed struct {
		PartialDocuments []partialDocument     `json:"partial_documents"`
		Version          int                   `json:"version"`
		Entries          []reviewArtifactEntry `json:"entries"`
	}
	if err = json.Unmarshal(data, &typed); err != nil {
		t.Fatal(err)
	}
	if groups := typed.Entries[0].Proposed.Evidence.Sequence; len(groups) != 2 || groups[0].Fields[0] != "eff_from" || groups[1].Key != "b" {
		t.Fatalf("decoded groups=%+v", groups)
	}
	again, err := json.Marshal(typed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, data) {
		t.Fatalf("re-encoded review differs:\n%s\n%s", again, data)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "validity-review.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = verifyValidityReview(buildMetadataReader{dir: dir}); err != nil {
		t.Fatal(err)
	}
	for _, evidence := range []string{`{"quote":"a","quote":"b"}`, `{"sequence":[{"fields":["eff_from"],"anchor":"dieu-1","quote":"q"}]}`, `[{"fields":["eff_from"],"quote":"a","quote":"b"}]`} {
		var entry reviewArtifactEntry
		if err = json.Unmarshal([]byte(`{"kind":"x","proposed":{"key":"a","number":"A","set":{},"reason":"","evidence":`+evidence+`,"reviewed":""}}`), &entry); err == nil {
			t.Fatalf("decoded malformed evidence %s", evidence)
		}
	}
}
