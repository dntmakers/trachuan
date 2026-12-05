package evaluation

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
)

func fixtureCase(id, question string, citations int, tags ...string) Case {
	c := Case{ID: id, Question: question, Tags: tags}
	for i := 0; i < citations; i++ {
		c.ExpectedCitations = append(c.ExpectedCitations, Expectation{DocNumber: "doc"})
	}
	c.ExpectAbstain = citations == 0
	if len(c.Tags) == 0 {
		c.Tags = []string{"identifier"}
	}
	return c
}

func TestCompareFixtures_ComparableSetAndReasons(t *testing.T) {
	previous := []Case{
		fixtureCase("a", "qa", 1),
		fixtureCase("b", "qb", 1),
		fixtureCase("c", "qc", 1),
		fixtureCase("d", "qd", 0, "negative"),
		fixtureCase("e", "qe", 1),
		fixtureCase("f", "qf", 1),
		fixtureCase("i", "qi", 1, "historical"),
		fixtureCase("j", "qj", 1, "historical"),
	}
	current := []Case{
		fixtureCase("g", "qg", 1),
		fixtureCase("a", "qa", 1, "identifier", "transition"),
		fixtureCase("b", "qb changed", 1),
		fixtureCase("c", "qc", 2),
		fixtureCase("d", "qd", 0, "negative"),
		fixtureCase("e", "qe", 1, "historical"),
		fixtureCase("f", "qf changed", 1, "historical"),
		fixtureCase("h", "qh", 1, "historical"),
		fixtureCase("i", "qi", 1),
		fixtureCase("j", "qj", 1, "historical", "multi_document"),
	}
	current[4].Notes = "notes are ignored"
	cohorts := map[string]string{"a": "development", "b": "development", "c": "development", "d": "development", "e": "development", "f": "development", "i": "development_period", "j": "development_period"}
	got, err := compareFixtures(previous, current, cohorts)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a", "d"}; !reflect.DeepEqual(got.comparable, want) {
		t.Fatalf("comparable = %v, want %v", got.comparable, want)
	}
	if want := []string{"a", "d"}; !reflect.DeepEqual(got.previousOrder, want) {
		t.Fatalf("previous order = %v, want %v", got.previousOrder, want)
	}
	want := []RevisedCase{{"b", "changed"}, {"c", "changed"}, {"e", "cohort"}, {"f", "cohort"}, {"g", "added"}, {"i", "cohort"}}
	if !reflect.DeepEqual(got.revised, want) {
		t.Fatalf("revised = %v, want %v", got.revised, want)
	}
}

func TestCompareFixtures_FixtureOrder(t *testing.T) {
	previous := []Case{fixtureCase("a", "qa", 1), fixtureCase("b", "qb", 1), fixtureCase("c", "qc", 1)}
	cohorts := map[string]string{"a": "development", "b": "development", "c": "development"}
	forward, reverse := 0.0, 0.0
	for _, rank := range []float64{1, 2, 6} {
		forward += 1 / rank
	}
	for _, rank := range []float64{6, 2, 1} {
		reverse += 1 / rank
	}
	if forward == reverse {
		t.Fatal("fixture ranks do not demonstrate order-dependent rounding")
	}
	for _, tc := range []struct {
		name    string
		current []Case
		refused bool
	}{
		{"reordered", []Case{previous[2], previous[1], previous[0]}, true},
		{"added", []Case{previous[0], fixtureCase("x", "qx", 1), previous[1], previous[2]}, false},
		{"revised", []Case{previous[0], fixtureCase("b", "changed", 1), previous[2]}, false},
		{"leaves cohort", []Case{previous[0], fixtureCase("b", "qb", 1, "historical"), previous[2]}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := compareFixtures(previous, tc.current, cohorts)
			if tc.refused && (err == nil || !strings.Contains(err.Error(), "reorders comparable cases")) {
				t.Fatalf("expected reorder refusal, got %v", err)
			}
			if !tc.refused && err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCompareFixtures_RefusesPeriodReordering(t *testing.T) {
	previous := []Case{fixtureCase("a", "qa", 1), fixtureCase("b", "qb", 1, "historical")}
	_, err := compareFixtures(previous, []Case{previous[1], previous[0]}, map[string]string{"a": "development", "b": "development_period"})
	if err == nil || !strings.Contains(err.Error(), "reorders comparable cases") {
		t.Fatalf("expected reorder refusal, got %v", err)
	}
}

func TestCompareFixtures_RefusesRemoval(t *testing.T) {
	previous := []Case{fixtureCase("a", "qa", 1), fixtureCase("b", "qb", 1)}
	for name, current := range map[string][]Case{
		"removal": {fixtureCase("a", "qa", 1)},
		"rename":  {fixtureCase("a", "qa", 1), fixtureCase("b2", "qb", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := compareFixtures(previous, current, map[string]string{"a": "development", "b": "development"})
			if err == nil || !strings.Contains(err.Error(), "removes case b") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestCompareFixtures_RefusesInconsistentPreviousCohorts(t *testing.T) {
	previous := []Case{fixtureCase("a", "qa", 1), fixtureCase("b", "qb", 1)}
	for name, cohorts := range map[string]map[string]string{
		"missing case": {"a": "development"},
		"extra case":   {"a": "development", "b": "development", "z": "development"},
		"renamed case": {"a": "development", "z": "development"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := compareFixtures(previous, previous, cohorts); err == nil {
				t.Fatal("inconsistent previous report accepted")
			}
		})
	}
}

func TestVNFixtures_AdoptionRevision(t *testing.T) {
	suite, err := VNSuite()
	if err != nil {
		t.Fatal(err)
	}
	const previousHash = "19d5e1af2b7031315db7a5164d28eda38d68ee7be364d8a332caca6f72649abf"
	data, ok := suite.PreviousDevelopment[previousHash]
	if !ok {
		t.Fatal("previous development fixture missing")
	}
	previous, err := loadPreviousDevelopment(suite, previousHash)
	if err != nil {
		t.Fatal(err)
	}
	if len(previous) != 65 || len(data) == 0 {
		t.Fatalf("previous fixture: %d cases", len(previous))
	}
	cohorts := map[string]string{}
	for _, c := range previous {
		cohorts[c.ID] = "development"
	}
	got, err := compareFixtures(previous, suite.Development, cohorts)
	if err != nil {
		t.Fatal(err)
	}
	var want []RevisedCase
	for _, id := range []string{"dev-018", "dev-022", "dev-033", "dev-039", "dev-052", "dev-070", "dev-088"} {
		want = append(want, RevisedCase{id, "cohort"})
	}
	if len(got.comparable) != 58 || !reflect.DeepEqual(got.revised, want) {
		t.Fatalf("comparable %d, revised %v", len(got.comparable), got.revised)
	}
}

func TestCompareFixtures_AbsentListEqualsEmpty(t *testing.T) {
	previous, err := LoadDevelopment(strings.NewReader(`[{"id":"n","question":"Câu hỏi không","expected_citations":[],"expect_abstain":true,"tags":["negative"]}]`))
	if err != nil {
		t.Fatal(err)
	}
	current, err := LoadDevelopment(strings.NewReader(`[{"id":"n","question":"Câu hỏi không","expect_abstain":true,"tags":["negative"]}]`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := compareFixtures(previous, current, map[string]string{"n": "development"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.comparable, []string{"n"}) || len(got.revised) != 0 {
		t.Fatalf("revision = %+v", got)
	}
}

func TestPreviousCohorts_RefusesCaseInBothCohorts(t *testing.T) {
	previous := Report{Cases: []CaseResult{
		{CaseID: "a", Cohort: "development", Mode: "exact", Arms: "hybrid", Limit: 8},
		{CaseID: "a", Cohort: "development_period", Mode: "exact", Arms: "hybrid", Limit: 20},
	}}
	if _, err := previousCohorts(&previous); err == nil || !strings.Contains(err.Error(), "two development cohorts") {
		t.Fatalf("error = %v", err)
	}
}

func TestResolveRevision_RefusesRecordsThatDifferFromFixture(t *testing.T) {
	date := retrieval.Date{Year: 2099, Month: 1, Day: 2}
	previousSuite, currentSuite := revisedSuites(t)
	baseline, _, err := Run(context.Background(), &recordedEngine{fakeEngine: fakeEngine{date: date}}, previousSuite, Options{EvaluationDate: date})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*CaseResult)
	}{
		{"intact", func(*CaseResult) {}},
		{"expected count differs", func(c *CaseResult) { c.Expected = 2 }},
		{"rank count differs", func(c *CaseResult) { c.Ranks = append(append([]int(nil), c.Ranks...), 0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := baseline
			previous.Cases = append([]CaseResult(nil), baseline.Cases...)
			for i, c := range previous.Cases {
				if c.CaseID == "moving" && c.Mode == "exact" && c.Arms == "hybrid" && c.Limit == 8 {
					tc.mutate(&previous.Cases[i])
				}
			}
			_, err := resolveRevision(currentSuite, &previous)
			if tc.name == "intact" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "differs from its development fixture") {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestRevision_PreviousReportWithPeriodCohort(t *testing.T) {
	previous := []revisionCase{
		{id: "a", r8: []int{1}, r20: []int{1}},
		{id: "h", r8: []int{1}, r20: []int{1}, cohort: "development_period"},
		{id: "j", r8: []int{1}, r20: []int{1}, cohort: "development_period"},
		{id: "k", r8: []int{1}, r20: []int{1}, cohort: "development_period"},
	}
	current := []revisionCase{
		{id: "a", r8: []int{1}, r20: []int{1}},
		{id: "h", r8: []int{1}, r20: []int{1}, cohort: "development_period"},
		{id: "j", r8: []int{1}, r20: []int{1}, cohort: "development_period", question: "changed"},
		{id: "k", r8: []int{1}, r20: []int{1}},
	}
	p, r := revisionPair(t, previous, current)
	if err := finishQuality(&r, &p); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []retrieval.Mode{"exact", "ann"} {
		n := developmentRecord(t, r, mode, "mrr", 8)
		if n.Revision == nil || n.Revision.Cases != 1 || !reflect.DeepEqual(n.Revision.Revised, []RevisedCase{{"k", "cohort"}}) || n.Status != "pass" {
			t.Fatalf("%s: %+v revision %+v", mode, n, n.Revision)
		}
	}
}
