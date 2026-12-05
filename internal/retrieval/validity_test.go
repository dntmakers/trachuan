package retrieval

import (
	"encoding/json"
	"testing"
	"time"
)

func TestStamp_EffectiveToIsFirstExcludedDay(t *testing.T) {
	from := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2021, time.January, 1, 0, 0, 0, 0, time.UTC)
	doc := Document{StatusClass: "in_force", IsCurrent: true, EffectiveFrom: &from, EffectiveTo: &to}
	for _, d := range []Date{{2020, time.December, 31}, {2021, time.January, 1}} {
		v, _ := stamp(doc, Arms{Date: d, AsOf: &d})
		if v.Current {
			t.Errorf("as of %s: current %v, want false", d.String(), v.Current)
		}
	}
}

func TestValidity_StatusBasis(t *testing.T) {
	got, _ := stamp(Document{StatusClass: "unknown", StatusBasis: "derived_from_consolidated"}, Arms{})
	if got.StatusBasis != "derived_from_consolidated" {
		t.Fatalf("status basis = %q", got.StatusBasis)
	}
}

func TestStamp_SynthesizedUnknownOmitsPresentedStatusBasis(t *testing.T) {
	date := Date{2025, time.January, 1}
	from := statusDay(2020, time.January, 1)
	validity, _ := stamp(Document{StatusClass: "in_force", StatusBasis: "manual_correction", EffectiveFrom: from}, Arms{AsOf: &date})
	identity := Identity{Country: "vn", DocumentKey: "vn:1"}
	result := present(Response{Hits: []Hit{{Identity: identity, Stamp: validity}}}, map[string]DocumentEntry{identity.DocumentKey: {}}, DetailCompact)
	data, err := json.Marshal(result.Documents[identity.DocumentKey].Status)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"class":"unknown","basis":"document_dates","current":false}` {
		t.Fatalf("presented status: %s", data)
	}
}

func TestShape_ConflictShownAsUnresolvedNonCurrent(t *testing.T) {
	a, recipe := shapeFixture("Nội dung")
	for i := range a.Primary.Dense {
		a.Primary.Dense[i].Document.ValidityConflict = true
	}
	for i := range a.Primary.Members {
		a.Primary.Members[i].Document.ValidityConflict = true
	}
	a.NonCurrent, a.Primary = a.Primary, ArmGroup{}
	a.IncludeNonCurrent = true
	got, err := Shape(a, recipe, 8, "hybrid")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Hits) != 0 || len(got.NonCurrent) != 1 || got.NonCurrent[0].Stamp.Current || !got.NonCurrent[0].Stamp.Unresolved {
		t.Fatalf("response: %+v", got)
	}
	d := Date{2025, time.January, 1}
	from := statusDay(2020, time.January, 1)
	v, gaps := stamp(Document{StatusClass: "in_force", IsCurrent: true, ValidityConflict: true, EffectiveFrom: from}, Arms{AsOf: &d})
	if !v.Unresolved || v.StatusClass != "unknown" || v.StatusBasis != "" || len(gaps) != 1 || gaps[0].Kind != "validity_conflict" {
		t.Fatalf("historical determination: validity=%+v gaps=%+v", v, gaps)
	}
}

func TestValidity_BothModesRoundTripDecisions(t *testing.T) {
	decision := ValidityDecision{Ordinal: 1, Layer: "source", RuleVersion: "1", Before: json.RawMessage(`{}`), After: json.RawMessage(`{}`)}
	for _, asOf := range []*Date{nil, {2025, time.January, 1}} {
		v, _ := stamp(Document{Decisions: []ValidityDecision{decision}}, Arms{AsOf: asOf})
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var got Validity
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Decisions) != 1 || got.Decisions[0].Layer != "source" {
			t.Fatalf("decisions: %s", data)
		}
	}
}

func TestShape_OneHistoricalNoticeForEveryResponsePath(t *testing.T) {
	date := Date{2025, time.January, 1}
	for _, tc := range []struct {
		name     string
		arms     Arms
		siblings bool
	}{
		{name: "rejected", arms: Arms{AsOf: &date, Validation: Validation{Accepted: false, Reason: "invalid_query", Message: "invalid"}}},
		{name: "empty", arms: Arms{AsOf: &date, Validation: Validation{Accepted: true}}},
		{name: "empty sibling recipe", arms: Arms{AsOf: &date, Validation: Validation{Accepted: true}}, siblings: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, recipe := shapeFixture("Nội dung")
			if tc.siblings {
				recipe.SiblingMerge = "article-clauses/1"
			}
			arms := tc.arms
			arms.Depths = Depths{Dense: recipe.DenseDepth, Lexical: recipe.LexicalDepth}
			got, err := Shape(arms, recipe, 8, "hybrid")
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, gap := range got.Gaps {
				if gap.Kind == "historical_document_dates" {
					count++
					if gap.Message != "Historical filtering uses document dates, not provision history or past suspension status. Document dates alone cannot establish historical in-force status." || gap.DocumentKey != "" || gap.Anchor != "" {
						t.Fatalf("notice: %+v", gap)
					}
				}
			}
			if count != 1 {
				t.Fatalf("historical notice count = %d, response %+v", count, got.Gaps)
			}
			if tc.name == "rejected" && (!got.Abstain || got.Reason != "invalid_query" || got.Message != "invalid") {
				t.Fatalf("rejected response changed: %+v", got)
			}
		})
	}
}
