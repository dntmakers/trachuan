package fetch

import (
	"reflect"
	"sort"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage/discover"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/internal/retrieval"
)

func TestHandOver_NumberVersionIdentityGuards(t *testing.T) {
	for _, tc := range []struct {
		normalize          func(string) string
		issuer, date, want string
	}{
		{retrieval.NormalizeNumberV2, "Government", "2024-01-01", "different_number"},
		{retrieval.NormalizeNumberV3, "Government", "2024-01-01", "match"},
		{retrieval.NormalizeNumberV3, "Other", "2024-01-01", "ambiguous"},
		{retrieval.NormalizeNumberV3, "Government", "2024-01-02", "different_date"},
		{retrieval.NormalizeNumberV3, "Government", "", "ambiguous"},
	} {
		a := normalizedIdentity("12  AB/2024", "Government", "2024-01-01", tc.normalize)
		b := normalizedIdentity("12 AB/2024", tc.issuer, tc.date, tc.normalize)
		if got := compareHandOver(a, b); got != tc.want {
			t.Errorf("issuer=%q date=%q: got %q want %q", tc.issuer, tc.date, got, tc.want)
		}
	}
}

func TestHandOver_RecordNumberVersion(t *testing.T) {
	number, issuer, date := "12 AB/2024", "Government", "2024-01-01"
	r := handOverRecord{complete: true, record: discover.HandOverRecord{Number: "12  AB/2024", Issuer: issuer, Date: date, ProbeState: "complete", Comparisons: []discover.HandOverComparison{{ID: "1", State: "match", Number: &number, Issuer: &issuer, Date: &date}}}}
	legacy := handOverEvidence{pairs: map[string][]handOverObservation{}}
	legacy.addRecord(r, nil, retrieval.NormalizeNumberV2)
	if got := decideHandOver(legacy.pairOutcomes(nil)); got.kind != "" {
		t.Fatalf("version 2 comparison: %+v", got)
	}
	e := handOverEvidence{pairs: map[string][]handOverObservation{}}
	e.addRecord(r, nil, retrieval.NormalizeNumberV3)
	if got := decideHandOver(e.pairOutcomes(nil)); got.kind != "source_replaced" {
		t.Fatalf("version 3 comparison: %+v", got)
	}
}

func TestHandOver_SourceReplaced(t *testing.T) {
	outcome := decideHandOver([]handOverPair{{key: "vn:vbpl:1", state: "match"}})
	if outcome.kind != "source_replaced" || !reflect.DeepEqual(outcome.keys, []string{"vn:vbpl:1"}) {
		t.Fatalf("outcome=%+v", outcome)
	}
}
func TestHandOver_AmbiguousKeepsBoth(t *testing.T) {
	for _, pairs := range [][]handOverPair{{{key: "vn:vbpl:1", state: "ambiguous"}}, {{key: "vn:vbpl:2", state: "match"}, {key: "vn:vbpl:1", state: "match"}}} {
		got := decideHandOver(pairs)
		if got.kind != "source_identity_ambiguous" {
			t.Fatalf("outcome=%+v", got)
		}
	}
}
func TestHandOver_DifferentDateKeepsBoth(t *testing.T) {
	if got := decideHandOver([]handOverPair{{key: "vn:vbpl:1", state: "different_date"}}); got.kind != "" {
		t.Fatalf("outcome=%+v", got)
	}
}
func TestHandOver_FailedFetchKeepsProvenMatch(t *testing.T) {
	secondary := handOverIdentity{number: "42", issuer: "A", date: "2026-01-01"}
	primary := handOverIdentity{number: "42", issuer: "A", date: "2026-01-01"}
	if got := compareHandOver(secondary, primary); got != "match" {
		t.Fatalf("comparison=%s", got)
	}
}
func TestHandOver_DiscoveryFetchConflictIsAmbiguous(t *testing.T) {
	a := handOverIdentity{number: "42", issuer: "A", date: "2026-01-01"}
	b := handOverIdentity{number: "42", issuer: "A", date: "2026-01-02"}
	if !identityConflict(a, b) {
		t.Fatal("missed conflicting date")
	}
}

func TestHandOver_ConflictsSurviveMissingIntermediateEvidence(t *testing.T) {
	e := handOverEvidence{pairs: map[string][]handOverObservation{}}
	for _, issuer := range []string{"A", "", "B"} {
		e.addRecord(handOverRecord{complete: true, record: discover.HandOverRecord{Number: "42", Issuer: issuer, Date: "2026-01-01"}}, nil, retrieval.NormalizeNumberV2)
	}
	if !e.conflict {
		t.Fatal("conflicting issuers were hidden by missing evidence")
	}
}

func TestHandOver_EvidenceOnlyIncludesComparedPairs(t *testing.T) {
	secondary := handOverIdentity{number: "42", issuer: "A", date: "2026-01-01"}
	evidence := handOverEvidence{secondary: secondary, hasSecondary: true, pairs: map[string][]handOverObservation{}, refs: []string{"secondary/document.json"}}
	primary := map[string]handOverFetched{
		"vn:vbpl:1": {done: true, identity: secondary, refs: []string{"match/detail.json"}},
		"vn:vbpl:2": {done: true, identity: handOverIdentity{number: "42", issuer: "A", date: "2026-01-02"}, refs: []string{"different-date/detail.json"}},
		"vn:vbpl:3": {done: true, identity: handOverIdentity{number: "43", issuer: "A", date: "2026-01-01"}, refs: []string{"unrelated-1/detail.json"}},
		"vn:vbpl:4": {done: true, identity: handOverIdentity{number: "44", issuer: "A", date: "2026-01-01"}, refs: []string{"unrelated-2/detail.json"}},
	}
	evidence.pairOutcomes(primary)
	sort.Strings(evidence.refs)
	want := []string{"different-date/detail.json", "match/detail.json", "secondary/document.json"}
	if !reflect.DeepEqual(evidence.refs, want) {
		t.Fatalf("refs=%v want=%v", evidence.refs, want)
	}
}

func TestHandOver_UnownedUnresolvedProbePreventsReplacement(t *testing.T) {
	number, issuer, date := "42", "A", "2026-01-01"
	e := handOverEvidence{pairs: map[string][]handOverObservation{}}
	e.addRecord(handOverRecord{complete: true, record: discover.HandOverRecord{Number: number, Issuer: issuer, Date: date, ProbeState: "complete", Comparisons: []discover.HandOverComparison{{ID: "1", State: "match", Number: &number, Issuer: &issuer, Date: &date}, {ID: "2", State: "ambiguous", Number: &number}}}}, map[string]handOverFetched{"vn:vbpl:1": {}}, retrieval.NormalizeNumberV2)
	if got := decideHandOver(e.pairOutcomes(map[string]handOverFetched{"vn:vbpl:1": {}})); got.kind != "source_identity_ambiguous" {
		t.Fatalf("outcome=%+v", got)
	}
}

func TestPrecedenceSkipped_FinalizedGapIsNotProvisional(t *testing.T) {
	evidence := "artifact/detail.json"
	item := store.ListStageItemArtifactsRow{State: "gap"}
	if precedenceSkipped(item, []store.Gap{{Kind: "source_replaced", EvidenceRef: &evidence}}) {
		t.Fatal("finalized gap treated as provisional")
	}
}

func TestHandOver_EveryDecisionKindIsRegistered(t *testing.T) {
	states := []string{"match", "ambiguous", "different_date", "different_number"}
	var cases [][]handOverPair
	cases = append(cases, nil)
	for _, a := range states {
		cases = append(cases, []handOverPair{{key: "vn:vbpl:1", state: a}})
		for _, b := range states {
			cases = append(cases, []handOverPair{{key: "vn:vbpl:1", state: a}, {key: "vn:vbpl:2", state: b}})
		}
	}
	for _, pairs := range cases {
		kind := decideHandOver(pairs).kind
		if kind == "" {
			continue
		}
		if err := detector.ValidateKind(kind); err != nil {
			t.Errorf("pairs %+v: %v", pairs, err)
		}
	}
}
