package build

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

func referenceGateFixture(digest string, articles int, rows [3][2]int) inheritanceGate {
	gate := inheritanceGate{Articles: articles, Rows: inheritanceGateRows(), ReferenceSHA256: &digest}
	for i := range gate.Rows {
		gate.Rows[i].Numerator, gate.Rows[i].Denominator = rows[i][0], rows[i][1]
	}
	all, fragments := gate.Rows, []taxonomy.ArticleID{}
	gate.AllEntryRows, gate.ExcludedFragments = &all, &fragments
	return gate
}

func withFragments(gate inheritanceGate, all [3][2]int, fragments ...taxonomy.ArticleID) inheritanceGate {
	rows := *gate.AllEntryRows
	for i := range rows {
		rows[i].Numerator, rows[i].Denominator = all[i][0], all[i][1]
	}
	gate.AllEntryRows, gate.ExcludedFragments = &rows, &fragments
	return gate
}

func TestInheritanceGate_LegacyRecordKeepsKeySet(t *testing.T) {
	legacy := `{"articles":100,"status":"pass","rows":[{"name":"level_2","numerator":100,"denominator":100,"floor":0.95,"status":"pass","value":1},{"name":"level_3","numerator":100,"denominator":100,"floor":0.9,"status":"pass","value":1},{"name":"deepest","numerator":100,"denominator":100,"floor":0.85,"status":"pass","value":1}]}`
	var gate inheritanceGate
	if err := json.Unmarshal([]byte(legacy), &gate); err != nil {
		t.Fatal(err)
	}
	if gate.ReferenceSHA256 != nil || !validInheritanceGate(gate) {
		t.Fatalf("legacy gate: %+v", gate)
	}
	data, err := json.Marshal(gate)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != legacy {
		t.Fatalf("legacy key set changed:\n%s\n%s", data, legacy)
	}
}

func TestInheritanceGate_ReadsReferenceRecord(t *testing.T) {
	gate := referenceGateFixture("", 0, [3][2]int{})
	finishReferenceGate(&gate, false)
	data, err := json.Marshal(gate)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"reference_sha256":""`) || !strings.Contains(string(data), `"reason":"no_reference"`) {
		t.Fatalf("reference record: %s", data)
	}
	var decoded inheritanceGate
	if err = json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ReferenceSHA256 == nil || *decoded.ReferenceSHA256 != "" || !validInheritanceGate(decoded) {
		t.Fatalf("decoded reference record: %+v", decoded)
	}
}

func TestInheritanceGate_VerifiesReferenceRecords(t *testing.T) {
	digest := strings.Repeat("a", 64)
	full := [3][2]int{{100, 100}, {90, 100}, {85, 100}}
	fragment, other := taxonomy.ArticleID{Key: "vn:vbpl:1", Anchor: "dieu-1"}, taxonomy.ArticleID{Key: "vn:vbpl:1", Anchor: "dieu-2"}
	for _, tc := range []struct {
		name    string
		gate    inheritanceGate
		invalid bool
		edit    func(*inheritanceGate)
		want    bool
		status  string
		reason  string
	}{
		{name: "absent", gate: referenceGateFixture("", 0, [3][2]int{}), want: true, status: "unavailable", reason: "no_reference"},
		{name: "pass", gate: referenceGateFixture(digest, 100, full), want: true, status: "pass"},
		{name: "fewer articles", gate: referenceGateFixture(digest, 99, full), want: true, status: "unavailable", reason: "fewer_than_100_articles"},
		{name: "invalid entries", gate: referenceGateFixture(digest, 100, full), invalid: true, want: true, status: "unavailable", reason: "reference_invalid"},
		{name: "no predictions", gate: referenceGateFixture(digest, 100, [3][2]int{{100, 100}, {0, 0}, {85, 100}}), want: true, status: "unavailable", reason: "no_predictions"},
		{name: "floor", gate: referenceGateFixture(digest, 100, [3][2]int{{94, 100}, {90, 100}, {85, 100}}), want: true, status: "fail", reason: "floor_failed"},
		{name: "absent with rows", gate: referenceGateFixture("", 0, full), want: false},
		{name: "absent with articles", gate: referenceGateFixture("", 100, [3][2]int{}), want: false},
		{name: "bad digest", gate: referenceGateFixture(strings.Repeat("A", 64), 100, full), want: false},
		{name: "short digest", gate: referenceGateFixture("abc", 100, full), want: false},
		{name: "claimed pass", gate: referenceGateFixture(digest, 100, full), invalid: true, edit: func(g *inheritanceGate) { g.Status, g.Reason = "pass", "" }, want: false},
		{name: "invalid entries below 100", gate: referenceGateFixture(digest, 99, full), edit: func(g *inheritanceGate) { g.Reason = "reference_invalid" }, want: false},
		{name: "legacy reason", gate: referenceGateFixture("", 0, [3][2]int{}), edit: func(g *inheritanceGate) { g.Reason = "fewer_than_100_articles" }, want: false},
		{name: "lowered floor", gate: referenceGateFixture(digest, 100, full), edit: func(g *inheritanceGate) { g.Rows[0].Floor = 0.5 }, want: false},
		{name: "fragments", gate: withFragments(referenceGateFixture(digest, 100, full), [3][2]int{{101, 102}, {91, 102}, {86, 102}}, fragment, other), want: true, status: "pass"},
		{name: "all entries fail", gate: withFragments(referenceGateFixture(digest, 100, full), [3][2]int{{100, 106}, {90, 106}, {85, 106}}, fragment), want: true, status: "pass"},
		{name: "no all-entry rows", gate: referenceGateFixture(digest, 100, full), edit: func(g *inheritanceGate) { g.AllEntryRows = nil }, want: false},
		{name: "no fragment list", gate: referenceGateFixture(digest, 100, full), edit: func(g *inheritanceGate) { g.ExcludedFragments = nil }, want: false},
		{name: "gated above all entries", gate: withFragments(referenceGateFixture(digest, 100, full), [3][2]int{{99, 99}, {90, 100}, {85, 100}}, fragment), want: false},
		{name: "rows differ without fragments", gate: withFragments(referenceGateFixture(digest, 100, full), [3][2]int{{100, 101}, {90, 100}, {85, 100}}), want: false},
		{name: "duplicate fragment", gate: withFragments(referenceGateFixture(digest, 100, full), [3][2]int{{101, 101}, {91, 101}, {86, 101}}, fragment, fragment), want: false},
		{name: "empty fragment", gate: withFragments(referenceGateFixture(digest, 100, full), [3][2]int{{101, 101}, {91, 101}, {86, 101}}, taxonomy.ArticleID{Key: "vn:vbpl:1"}), want: false},
		{name: "more fragments than articles", gate: withFragments(referenceGateFixture(digest, 1, full), [3][2]int{{101, 101}, {91, 101}, {86, 101}}, fragment, other), want: false},
		{name: "absent with fragments", gate: withFragments(referenceGateFixture("", 0, [3][2]int{}), [3][2]int{}, fragment), want: false},
		{name: "tampered all-entry status", gate: withFragments(referenceGateFixture(digest, 100, full), [3][2]int{{100, 106}, {90, 106}, {85, 106}}, fragment), edit: func(g *inheritanceGate) {
			rows := *g.AllEntryRows
			rows[0].Status = "pass"
			g.AllEntryRows = &rows
		}, want: false},
		{name: "legacy with cohorts", gate: referenceGateFixture(digest, 100, full), edit: func(g *inheritanceGate) { g.ReferenceSHA256 = nil }, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate := tc.gate
			finishReferenceGate(&gate, tc.invalid)
			if tc.status != "" && (gate.Status != tc.status || gate.Reason != tc.reason) {
				t.Fatalf("status %q reason %q, want %q %q", gate.Status, gate.Reason, tc.status, tc.reason)
			}
			if tc.edit != nil {
				tc.edit(&gate)
			}
			if got := validInheritanceGate(gate); got != tc.want {
				t.Fatalf("valid=%t, want %t: %+v", got, tc.want, gate)
			}
		})
	}
}
