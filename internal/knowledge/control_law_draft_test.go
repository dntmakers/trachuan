package knowledge

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func validControlLawDraft(id string) string {
	return "- id: \"" + id + "\"\n" +
		"  kind: control_law_link\n" +
		"  target: { key: \"vn:vbpl:1\", anchor: \"dieu-5\" }\n" +
		"  claim: { control: { code: \"nist\", version: \"1\", citation: \"AC-1\" }, relation_kind: related }\n" +
		"  evidence: { quote: \"exact text of the target provision\" }\n" +
		"  reviewed: { date: \"2099-11-18\", by: \"owner\", method: \"human\" }\n"
}

func fullValidDependsBlock() string {
	return "  depends:\n" +
		"    contract: 1\n" +
		"    target:" + validProvision("      ") +
		"    target_own_sha256: \"" + testHash("d") + "\"\n" +
		"    control_sha256: \"" + testHash("e") + "\"\n"
}

func TestParseControlLawDrafts_ValidAndOrderPreserved(t *testing.T) {
	second := strings.Replace(validControlLawDraft("law-a"), `"AC-1"`, `"AC-2"`, 1)
	second = strings.Replace(second,
		`reviewed: { date: "2099-11-18", by: "owner", method: "human" }`,
		"reviewed:\n    date: \"2099-11-19\"\n    by: \"primary\"\n    method: \"model-adjudicated\"\n    batch: \"batch-links\"\n    sample_read: 2\n    sample_of: 10",
		1,
	)
	input := validControlLawDraft("law-z") + second
	drafts, err := ParseControlLawDrafts([]byte(input))
	if err != nil {
		t.Fatalf("ParseControlLawDrafts: %v", err)
	}
	if len(drafts) != 2 {
		t.Fatalf("len(drafts) = %d, want 2", len(drafts))
	}
	if drafts[0].ID != "law-z" || drafts[1].ID != "law-a" {
		t.Fatalf("order = [%s, %s], want [law-z, law-a]", drafts[0].ID, drafts[1].ID)
	}
	if drafts[0].Control != (ControlKey{Code: "nist", Version: "1", Citation: "AC-1"}) || drafts[0].TargetKey != "vn:vbpl:1" || drafts[0].TargetAnchor != "dieu-5" || drafts[0].RelationKind != "related" || drafts[0].Quote != "exact text of the target provision" || drafts[0].Reviewed.Method != "human" {
		t.Fatalf("drafts[0] = %+v", drafts[0])
	}
	if drafts[1].Reviewed.Method != "model-adjudicated" || drafts[1].Reviewed.Batch != "batch-links" || drafts[1].Reviewed.SampleRead != 2 || drafts[1].Reviewed.SampleOf != 10 {
		t.Fatalf("drafts[1].Reviewed = %+v", drafts[1].Reviewed)
	}
}

func TestParseControlLawDrafts_Empty(t *testing.T) {
	for _, input := range []string{"", "# comments only\n", "[]\n"} {
		drafts, err := ParseControlLawDrafts([]byte(input))
		if err != nil || len(drafts) != 0 {
			t.Fatalf("input %q: drafts = %+v, err = %v", input, drafts, err)
		}
	}
}

func TestParseControlLawDrafts_RefusalsAndNoEcho(t *testing.T) {
	secretQuote := "secret unique draft quote string"
	shortQuote := "shortSEC"
	badID := "BAD_SENTINEL_ID"
	badAnchor := "BAD_ANCHOR_SENTINEL"
	badKey := "vn:BAD_KEY_SENTINEL#frag"
	badRel := "BAD_REL_SENTINEL"
	unknownField := "sentinel_unknown_field"
	unknownVal := "sentinel_unknown_val"
	badBatch := "batch-sentinel-xyz"
	base := strings.Replace(validControlLawDraft("law-a"), "exact text of the target provision", secretQuote, 1)

	for name, tc := range map[string]struct {
		input      string
		wantExact  string
		wantSubstr string
	}{
		"depends present with full valid block": {
			input:     base + fullValidDependsBlock(),
			wantExact: `law-a: unknown field "depends"`,
		},
		"unknown top field never echoes field name or value": {
			input:     base + "  " + unknownField + ": \"" + unknownVal + "\"\n",
			wantExact: "law-a: unknown field",
		},
		"unknown nested field never echoes field name or value": {
			input:      strings.Replace(base, `citation: "AC-1"`, `citation: "AC-1", `+unknownField+`: "`+unknownVal+`"`, 1),
			wantSubstr: "law-a.claim.control: unknown field",
		},
		"bad id uses ordinal subject and never echoes bad id": {
			input:     strings.Replace(base, `id: "law-a"`, `id: "`+badID+`"`, 1),
			wantExact: "entry 0: invalid id",
		},
		"bad id paired with short quote never echoes either": {
			input:     strings.Replace(strings.Replace(base, `id: "law-a"`, `id: "`+badID+`"`, 1), secretQuote, shortQuote, 1),
			wantExact: "entry 0: invalid id; evidence.quote: must have 10 to 200 characters",
		},
		"bad anchor never echoes anchor": {
			input:     strings.Replace(base, `anchor: "dieu-5"`, `anchor: "`+badAnchor+`"`, 1),
			wantExact: "law-a.target.anchor: invalid anchor",
		},
		"bad relation never echoes relation": {
			input:     strings.Replace(base, `relation_kind: related`, `relation_kind: "`+badRel+`"`, 1),
			wantExact: "law-a.claim.relation_kind: value is not allowed",
		},
		"invalid target key never echoes key": {
			input:      strings.Replace(base, `key: "vn:vbpl:1"`, `key: "`+badKey+`"`, 1),
			wantSubstr: "law-a.target.key: invalid law document key",
		},
		"wrong kind review_decision": {
			input:     strings.Replace(base, "kind: control_law_link", "kind: review_decision", 1),
			wantExact: "law-a: kind must be control_law_link",
		},
		"wrong kind provision_effect": {
			input:     strings.Replace(base, "kind: control_law_link", "kind: provision_effect", 1),
			wantExact: "law-a: kind must be control_law_link",
		},
		"duplicate identity within drafts with different quote and reviewed": {
			input: base + strings.Replace(
				strings.Replace(
					strings.Replace(base, `id: "law-a"`, `id: "law-b"`, 1),
					secretQuote, "another completely distinct quote text", 1,
				),
				`by: "owner"`, `by: "primary"`, 1,
			),
			wantExact: "law-b: same identity as an earlier entry",
		},
		"duplicate id within drafts": {
			input:     base + strings.Replace(base, `"AC-1"`, `"AC-2"`, 1),
			wantExact: "law-a: duplicate id",
		},
		"quote too short never echoes short quote": {
			input:     strings.Replace(base, secretQuote, shortQuote, 1),
			wantExact: "law-a.evidence.quote: must have 10 to 200 characters",
		},
		"suffixed anchor": {
			input:     strings.Replace(base, `anchor: "dieu-5"`, `anchor: "dieu-5~2"`, 1),
			wantExact: "law-a.target.anchor: a ~k component is refused",
		},
		"mixed countries": {
			input:     base + strings.Replace(strings.Replace(base, `id: "law-a"`, `id: "law-b"`, 1), `key: "vn:vbpl:1"`, `key: "sg:act:1"`, 1),
			wantExact: "drafts must belong to one country",
		},
		"batch sample_read below tenth": {
			input: strings.Replace(base,
				`reviewed: { date: "2099-11-18", by: "owner", method: "human" }`,
				"reviewed: { date: \"2099-11-18\", by: \"primary\", method: \"model-adjudicated\", batch: \""+badBatch+"\", sample_read: 1, sample_of: 11 }",
				1,
			),
			wantSubstr: "sample_read must be at least a tenth",
		},
		"batch sample_read exceeds sample_of": {
			input: strings.Replace(base,
				`reviewed: { date: "2099-11-18", by: "owner", method: "human" }`,
				"reviewed: { date: \"2099-11-18\", by: \"primary\", method: \"model-adjudicated\", batch: \""+badBatch+"\", sample_read: 6, sample_of: 5 }",
				1,
			),
			wantSubstr: "sample_read must be at least a tenth",
		},
		"batch disagrees on sample numbers without echoing batch": {
			input: strings.Replace(base,
				`reviewed: { date: "2099-11-18", by: "owner", method: "human" }`,
				"reviewed: { date: \"2099-11-18\", by: \"primary\", method: \"model-adjudicated\", batch: \""+badBatch+"\", sample_read: 2, sample_of: 10 }",
				1,
			) + strings.Replace(
				strings.Replace(
					strings.Replace(base, `id: "law-a"`, `id: "law-b"`, 1),
					`"AC-1"`, `"AC-2"`, 1,
				),
				`reviewed: { date: "2099-11-18", by: "owner", method: "human" }`,
				"reviewed: { date: \"2099-11-18\", by: \"primary\", method: \"model-adjudicated\", batch: \""+badBatch+"\", sample_read: 3, sample_of: 10 }",
				1,
			),
			wantExact: "law-b.reviewed.batch: disagrees on its sample numbers",
		},
		"batch exceeds sample_of without echoing batch": {
			input: strings.Replace(base,
				`reviewed: { date: "2099-11-18", by: "owner", method: "human" }`,
				"reviewed: { date: \"2099-11-18\", by: \"primary\", method: \"model-adjudicated\", batch: \""+badBatch+"\", sample_read: 1, sample_of: 1 }",
				1,
			) + strings.Replace(
				strings.Replace(
					strings.Replace(base, `id: "law-a"`, `id: "law-b"`, 1),
					`"AC-1"`, `"AC-2"`, 1,
				),
				`reviewed: { date: "2099-11-18", by: "owner", method: "human" }`,
				"reviewed: { date: \"2099-11-18\", by: \"primary\", method: \"model-adjudicated\", batch: \""+badBatch+"\", sample_read: 1, sample_of: 1 }",
				1,
			),
			wantExact: "law-b.reviewed.batch: has more entries than sample_of",
		},
		"invalid yaml does not echo input": {
			input:     "- id: \"law-a\"\n  " + unknownField + ": [unclosed\n",
			wantExact: "decode: invalid yaml",
		},
		"not a list": {
			input:     "id: \"law-a\"\n",
			wantExact: "the file must be one list",
		},
		"further document": {
			input:     base + "---\n" + base,
			wantExact: "further documents are refused",
		},
		"anchor refused": {
			input:      strings.Replace(base, `quote: "`, `quote: &q "`, 1),
			wantSubstr: "anchors are refused",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseControlLawDrafts([]byte(tc.input))
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			var valErr *ValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("expected *ValidationError, got %T: %v", err, err)
			}
			if tc.wantExact != "" {
				if len(valErr.Problems) != 1 || valErr.Problems[0] != tc.wantExact {
					t.Fatalf("problems = %q, want [%q]", valErr.Problems, tc.wantExact)
				}
			}
			if tc.wantSubstr != "" && !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("err = %q, want substring %q", err.Error(), tc.wantSubstr)
			}
			for _, secret := range []string{secretQuote, shortQuote, badID, badAnchor, badKey, badRel, unknownField, unknownVal, badBatch} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("error leaked %q: %v", secret, err)
				}
			}
		})
	}
}

func TestParseControlLawDrafts_EntryLimitAndRealParseMessagesUnchanged(t *testing.T) {
	var b strings.Builder
	for i := range MaxEntries + 1 {
		fmt.Fprintf(&b, "- id: \"e-%05d\"\n", i)
	}
	_, err := ParseControlLawDrafts([]byte(b.String()))
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("file has more than %d entries", MaxEntries)) {
		t.Fatalf("err = %v, want max entries error", err)
	}

	_, realErr := Parse("vn", []byte(validControlLaw("law-a")+"  extra_real_field: \"x\"\n"))
	if realErr == nil || !strings.Contains(realErr.Error(), `unknown field "extra_real_field"`) {
		t.Fatalf("real Parse error changed: %v", realErr)
	}
}
