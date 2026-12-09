package source

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecodeCorrections_RejectsUnsafeYAMLGraph(t *testing.T) {
	for _, raw := range []string{
		"- key: x\n  number: n\n  evidence: &e {quote: q}\n",
		"- key: x\n  number: n\n  evidence: {quote: q}\n- key: y\n  number: m\n  evidence: *e\n",
		"- key: x\n  number: n\n  evidence: !custom {quote: q}\n",
		"- key: x\n  number: n\n  evidence: !<tag:example.org,2026:custom> {quote: q}\n",
		"- key: x\n  number: n\n  evidence: !!custom {quote: q}\n",
		"- key: x\n  number: n\n  evidence: !!str {quote: q}\n",
		"- key: x\n  number: n\n  set: {eff_from: '2024-01-01', eff_to: null}\n  evidence: {anchor: a, quote: q}\n",
		"- key: x\n  number: n\n  hold: true\n  evidence: {key: null, anchor: a, quote: q}\n",
		"- key: x\n  number: n\n  set: {eff_from: }\n  evidence: {anchor: a, quote: q}\n",
		"- key: x\n  key: y\n  number: n\n  evidence: {quote: q}\n",
		"- key: x\n  number: n\n  evidence: {quote: q, quote: r}\n",
	} {
		if _, err := DecodeCorrections([]byte(raw)); err == nil {
			t.Errorf("accepted unsafe YAML graph %q", raw)
		}
	}
}

func TestDecodeCorrections_RejectsBoundsBeforeMaterialization(t *testing.T) {
	tooLarge := strings.Repeat(" ", 8<<20+1)
	if _, err := DecodeCorrections([]byte(tooLarge)); err == nil {
		t.Fatal("accepted oversized correction input")
	}
	tooMany := strings.Repeat("- key: x\n  number: n\n", 20001)
	if _, err := DecodeCorrections([]byte(tooMany)); err == nil {
		t.Fatal("accepted too many correction entries")
	}
}

func TestDecodeCorrections_SequenceEvidence(t *testing.T) {
	entries, err := DecodeCorrections([]byte("- key: target\n  number: n\n  set: {eff_from: '2024-01-01', eff_to: '2025-01-01'}\n  evidence:\n    - fields: [eff_to]\n      anchor: end\n      quote: later\n    - fields: [eff_from]\n      anchor: start\n      quote: earlier\n"))
	if err != nil {
		t.Fatal(err)
	}
	groups, err := NormalizeCorrectionEvidence(entries[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].Fields[0] != "eff_from" || groups[1].Fields[0] != "eff_to" {
		t.Fatalf("unexpected normalized groups: %#v", groups)
	}
}

func TestNormalizeCorrectionEvidence_CoversActionsAndOrdersFields(t *testing.T) {
	status := "active"
	from := "2024-01-01"
	eligible := true
	correction := Correction{
		Set:      CorrectionSet{StatusClass: &status, EffFrom: &from},
		Eligible: &eligible,
		Hold:     true,
		Evidence: CorrectionEvidence{Sequence: []CorrectionEvidenceGroup{
			{Fields: []string{"hold", "status_class"}, Anchor: "second", Quote: "second"},
			{Fields: []string{"eligible", "eff_from"}, Anchor: "first", Quote: "first"},
		}},
	}
	groups, err := NormalizeCorrectionEvidence(correction)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(groups[0].Fields, ",") != "status_class,hold" || strings.Join(groups[1].Fields, ",") != "eff_from,eligible" {
		t.Fatalf("unexpected normalized field order: %#v", groups)
	}
}

func TestNormalizeCorrectionEvidence_RejectsUncoveredAndDuplicateGroups(t *testing.T) {
	from := "2024-01-01"
	to := "2025-01-01"
	for name, tc := range map[string]struct {
		correction Correction
	}{
		"uncovered action":     {Correction{Set: CorrectionSet{EffFrom: &from, EffTo: &to}, Evidence: CorrectionEvidence{Sequence: []CorrectionEvidenceGroup{{Fields: []string{"eff_from"}, Anchor: "a", Quote: "q"}}}}},
		"field without action": {Correction{Set: CorrectionSet{EffFrom: &from}, Evidence: CorrectionEvidence{Sequence: []CorrectionEvidenceGroup{{Fields: []string{"eff_to"}, Anchor: "a", Quote: "q"}}}}},
		"duplicate action": {Correction{Set: CorrectionSet{EffFrom: &from}, Evidence: CorrectionEvidence{Sequence: []CorrectionEvidenceGroup{
			{Fields: []string{"eff_from"}, Anchor: "a", Quote: "q"},
			{Fields: []string{"eff_from"}, Anchor: "b", Quote: "r"},
		}}}},
		"empty sequence": {Correction{Set: CorrectionSet{EffFrom: &from}, Evidence: CorrectionEvidence{Sequence: []CorrectionEvidenceGroup{}}}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NormalizeCorrectionEvidence(tc.correction)
			if err == nil {
				t.Fatal("expected normalization error")
			}
		})
	}
}

func TestNormalizeCorrectionEvidence_ReportsSingleMissingAction(t *testing.T) {
	from := "2024-01-01"
	to := "2025-01-01"
	_, err := NormalizeCorrectionEvidence(Correction{
		Set: CorrectionSet{EffFrom: &from, EffTo: &to},
		Evidence: CorrectionEvidence{Sequence: []CorrectionEvidenceGroup{{
			Fields: []string{"eff_from"}, Anchor: "a", Quote: "q",
		}}},
	})
	if err == nil || !strings.Contains(err.Error(), `"eff_to"`) {
		t.Fatalf("missing required action error: %v", err)
	}
}

func TestParseCorrections_RejectsUncoveredActionBeforeSourceLookup(t *testing.T) {
	raw := "- key: absent-source\n  number: n\n  set: {eff_from: '2024-01-01'}\n  evidence:\n    - fields: [hold]\n      anchor: a\n      quote: q\n"
	if _, err := ParseCorrections([]byte(raw)); err == nil {
		t.Fatal("accepted an uncovered action for a missing source")
	}
}

func TestNormalizeCorrectionEvidence_FalseHoldIsNotAnAction(t *testing.T) {
	eligible := false
	groups, err := NormalizeCorrectionEvidence(Correction{
		Eligible: &eligible,
		Hold:     false,
		Evidence: CorrectionEvidence{Sequence: []CorrectionEvidenceGroup{{
			Fields: []string{"eligible"}, Anchor: "a", Quote: "q",
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || len(groups[0].Fields) != 1 || groups[0].Fields[0] != "eligible" {
		t.Fatalf("unexpected normalized groups: %#v", groups)
	}
}

func TestParseCorrections_RealInputNormalizes(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "sources", "vn-corrections.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := ParseCorrections(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if _, err := NormalizeCorrectionEvidence(entry); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCorrectionEvidenceGroup_DocumentKey(t *testing.T) {
	for _, tc := range []struct {
		group CorrectionEvidenceGroup
		want  string
	}{
		{CorrectionEvidenceGroup{Anchor: "dieu-1", Quote: "q"}, "target"},
		{CorrectionEvidenceGroup{Key: "other", Anchor: "dieu-1", Quote: "q"}, "other"},
		{CorrectionEvidenceGroup{URL: "https://example.org", Quote: "q"}, ""},
	} {
		if got := tc.group.DocumentKey("target"); got != tc.want {
			t.Errorf("%+v: got %q want %q", tc.group, got, tc.want)
		}
	}
}

func TestDecodeCorrections_EnforcesGroupAndQuoteBounds(t *testing.T) {
	manyGroups := "- key: x\n  number: n\n  evidence:\n"
	for i := 0; i < 6; i++ {
		manyGroups += "    - fields: [hold]\n      quote: q\n"
	}
	if _, err := DecodeCorrections([]byte(manyGroups)); err == nil {
		t.Fatal("accepted too many evidence groups")
	}
	longQuote := "- key: x\n  number: n\n  evidence: {quote: '" + strings.Repeat("q", 4097) + "'}\n"
	if _, err := DecodeCorrections([]byte(longQuote)); err == nil {
		t.Fatal("accepted oversized evidence quote")
	}
}
