package parse

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

const cisFixtureDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestCISBenchmark_Inventory(t *testing.T) {
	pages := cisFixtureChecklist()
	pages[1].Blocks = slices.Insert(pages[1].Blocks, 6, cisFixtureBlock(34, 110, 10, "2.1"), cisFixtureBlock(95, 110, 10, "Introduction"))
	checklist, err := cisReadChecklist(pages, 8, cisFixtureGeometry(), cisFixtureSummary())
	if err != nil {
		t.Fatal(err)
	}
	body, err := cisReadBody(cisFixtureBody(), 2, cisFixtureGeometry(), cisFixtureMain())
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := cisBenchmarkInventory(checklist, body, cisFixtureDigest, cisExceptions{}, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []Node{
		{Citation: "1", CitationNorm: "1", Kind: "section", Parent: -1, Ordinal: 0, PublisherTitle: "First branch", Body: "Introductory prose.", Status: "active"},
		{Citation: "1.1", CitationNorm: "1.1", Kind: "recommendation", Parent: 0, Ordinal: 1, PublisherTitle: "First item", Status: "active"},
		{Citation: "2", CitationNorm: "2", Kind: "section", Parent: -1, Ordinal: 2, PublisherTitle: "Second branch", Body: "Standalone prose.", Status: "active"},
		{Citation: "2.1", CitationNorm: "2.1", Kind: "section", Parent: 2, Ordinal: 3, PublisherTitle: "Introduction", Status: "active"},
	}
	if !reflect.DeepEqual(cisWithoutBlocks(t, nodes), want) {
		t.Fatalf("inventory mismatch: %#v", nodes)
	}
}

func cisFixtureWalks() ([]cisChecklistRow, []cisBodyHeading) {
	return []cisChecklistRow{
		{ID: "1", Title: "Clocks", Page: 10},
		{ID: "1.1", Title: "First", Page: 10, Assessment: "Manual"},
		{ID: "1.2", Title: "Second", Page: 11, Assessment: "Automated"},
		{ID: "1.3", Title: "Third", Page: 12, Assessment: "Manual"},
		{ID: "2", Title: "Notes", Page: 12},
	}, []cisBodyHeading{
		{ID: "1", Title: "Clocks", Page: 2},
		{ID: "1.1", Title: "First", Page: 3, Assessment: "Manual", Profile: true},
		{ID: "1.2", Title: "Second", Page: 5, Assessment: "Automated", Profile: true},
		{ID: "1.3", Title: "Third", Page: 7, Assessment: "Manual", Profile: true},
		{ID: "2", Title: "Notes", Page: 8},
	}
}

func TestCISBenchmark_InventoryRejects(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func([]cisChecklistRow, []cisBodyHeading)
	}{
		{"equal count ID swap", func(_ []cisChecklistRow, b []cisBodyHeading) { b[1].ID, b[3].ID = b[3].ID, b[1].ID }},
		{"equal count substitution", func(r []cisChecklistRow, _ []cisBodyHeading) { r[3].ID = "1.4" }},
		{"wrong assessment", func(_ []cisChecklistRow, b []cisBodyHeading) { b[2].Assessment = "Manual" }},
		{"equal count kind swap", func(r []cisChecklistRow, _ []cisBodyHeading) { r[0].Assessment, r[1].Assessment = r[1].Assessment, "" }},
		{"unmarked profile", func(_ []cisChecklistRow, b []cisBodyHeading) { b[1].Profile = false }},
		{"missing parent", func(r []cisChecklistRow, b []cisBodyHeading) { r[1].ID, b[1].ID = "1.2.1", "1.2.1" }},
		{"closed parent", func(r []cisChecklistRow, b []cisBodyHeading) {
			r[3].ID, b[3].ID = "2", "2"
			r[3].Assessment, b[3].Assessment, b[3].Profile = "", "", false
			r[4].ID, b[4].ID = "1.3", "1.3"
		}},
		{"assessed parent", func(r []cisChecklistRow, b []cisBodyHeading) {
			r[2].ID, b[2].ID = "1.1.1", "1.1.1"
			r[3].ID, b[3].ID = "1.2", "1.2"
		}},
		{"noninitial sibling", func(r []cisChecklistRow, b []cisBodyHeading) { r[1].ID, b[1].ID = "1.2", "1.2" }},
		{"repeated sibling", func(r []cisChecklistRow, b []cisBodyHeading) { r[3].ID, b[3].ID = "1.2", "1.2" }},
		{"skipped sibling", func(r []cisChecklistRow, b []cisBodyHeading) { r[3].ID, b[3].ID = "1.4", "1.4" }},
		{"unrecognized assessment", func(r []cisChecklistRow, b []cisBodyHeading) { r[1].Assessment, b[1].Assessment = "Other", "Other" }},
		{"reversed body pages", func(_ []cisChecklistRow, b []cisBodyHeading) { b[2].Page = 2 }},
		{"reversed summary pages", func(r []cisChecklistRow, _ []cisBodyHeading) { r[2].Page = 9 }},
		{"bad citation", func(r []cisChecklistRow, b []cisBodyHeading) { r[1].ID, b[1].ID = "1.01", "1.01" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, b := cisFixtureWalks()
			tc.change(r, b)
			cisWantInvalid(t, r, b, cisFixtureDigest, cisExceptions{})
		})
	}
	r, b := cisFixtureWalks()
	cisWantInvalid(t, r[:4], b, cisFixtureDigest, cisExceptions{})
	cisWantInvalid(t, r, b[:4], cisFixtureDigest, cisExceptions{})
	cisWantInvalid(t, nil, nil, cisFixtureDigest, cisExceptions{})
}

func cisWantInvalid(t *testing.T, r []cisChecklistRow, b []cisBodyHeading, sha string, exceptions cisExceptions) {
	t.Helper()
	nodes, err := cisBenchmarkInventory(r, b, sha, exceptions, false)
	if err == nil || nodes != nil || strings.Contains(err.Error(), "Clocks") {
		t.Fatalf("expected private inventory rejection, got %d nodes, %v", len(nodes), err)
	}
}

func TestCISBenchmark_PrintedGap(t *testing.T)    { cisTestException(t, false) }
func TestCISBenchmark_ChecklistOnly(t *testing.T) { cisTestException(t, true) }

func TestCISBenchmark_OmissionCannotReopenParent(t *testing.T) {
	r, b := cisFixtureWalks()
	r[2].ID, r[2].Assessment = "2", ""
	r[3].ID = "1.2"
	b[3].ID = "1.2"
	b = slices.Delete(b[:4], 2, 3)
	proof := cisEvidence{ID: "2", Before: "1.1", After: "1.2", Reviewed: true, SourceSHA: cisFixtureDigest, SummaryBefore: 10, SummaryAfter: 12, BodyBefore: 3, BodyAfter: 7}
	cisWantInvalid(t, r[:4], b, cisFixtureDigest, cisExceptions{omissions: []cisOmission{{cisEvidence: proof, SummaryPage: 11}}})
}

func cisTestException(t *testing.T, omission bool) {
	t.Helper()
	allRows, allBodies := cisFixtureWalks()
	rows := slices.Delete(slices.Clone(allRows), 2, 3)
	bodies := slices.Delete(slices.Clone(allBodies), 2, 3)
	proof := cisEvidence{ID: "1.2", Before: "1.1", After: "1.3", Reviewed: true, SourceSHA: cisFixtureDigest, SummaryBefore: 10, SummaryAfter: 12, BodyBefore: 3, BodyAfter: 7}
	if omission {
		rows = allRows
	}
	exceptions := func(e cisEvidence) cisExceptions {
		if omission {
			return cisExceptions{omissions: []cisOmission{{cisEvidence: e, SummaryPage: 11}}}
		}
		return cisExceptions{gaps: []cisEvidence{e}}
	}
	got, err := cisBenchmarkInventory(rows, bodies, cisFixtureDigest, exceptions(proof), false)
	if err != nil || len(got) != 4 || got[2].Citation != "1.3" || got[2].Parent != 0 || got[2].Ordinal != 2 || got[3].Citation != "2" || got[3].Ordinal != 3 {
		t.Errorf("wrong surviving sequence, %d nodes, %v", len(got), err)
	}
	t.Run("no exception", func(t *testing.T) { cisWantInvalid(t, rows, bodies, cisFixtureDigest, cisExceptions{}) })
	t.Run("reappearance", func(t *testing.T) { cisWantInvalid(t, allRows, allBodies, cisFixtureDigest, exceptions(proof)) })
	t.Run("body only", func(t *testing.T) { cisWantInvalid(t, rows[:2], allBodies, cisFixtureDigest, exceptions(proof)) })
	t.Run("invalid matching digest", func(t *testing.T) {
		bad := proof
		bad.SourceSHA = ""
		cisWantInvalid(t, rows, bodies, "", exceptions(bad))
	})
	t.Run("duplicate approval", func(t *testing.T) {
		bad := exceptions(proof)
		bad.gaps = append(bad.gaps, bad.gaps...)
		bad.omissions = append(bad.omissions, bad.omissions...)
		cisWantInvalid(t, rows, bodies, cisFixtureDigest, bad)
	})
	for _, tc := range []struct {
		name   string
		change func(*cisEvidence)
	}{
		{"no review", func(e *cisEvidence) { e.Reviewed = false }},
		{"changed digest", func(e *cisEvidence) { e.SourceSHA = strings.Repeat("b", 64) }},
		{"wrong ID", func(e *cisEvidence) { e.ID = "1.7" }},
		{"changed predecessor", func(e *cisEvidence) { e.Before = "1" }},
		{"changed successor", func(e *cisEvidence) { e.After = "2" }},
		{"wrong summary before", func(e *cisEvidence) { e.SummaryBefore++ }},
		{"wrong summary after", func(e *cisEvidence) { e.SummaryAfter-- }},
		{"wrong body before", func(e *cisEvidence) { e.BodyBefore++ }},
		{"wrong body after", func(e *cisEvidence) { e.BodyAfter-- }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := proof
			tc.change(&bad)
			cisWantInvalid(t, rows, bodies, cisFixtureDigest, exceptions(bad))
		})
	}
	if omission {
		t.Run("wrong row page", func(t *testing.T) {
			bad := exceptions(proof)
			bad.omissions[0].SummaryPage++
			cisWantInvalid(t, rows, bodies, cisFixtureDigest, bad)
		})
		t.Run("no row", func(t *testing.T) {
			cisWantInvalid(t, slices.Delete(slices.Clone(rows), 2, 3), bodies, cisFixtureDigest, exceptions(proof))
		})
	} else {
		t.Run("gap cannot omit row", func(t *testing.T) { cisWantInvalid(t, allRows, bodies, cisFixtureDigest, exceptions(proof)) })
	}
}
