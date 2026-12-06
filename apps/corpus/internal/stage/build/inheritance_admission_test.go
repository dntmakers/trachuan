package build

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

func admissionNodes() map[string]taxonomyNode {
	return map[string]taxonomyNode{
		"1":         {id: 1, level: 1, code: "1", status: "active"},
		"1.1":       {id: 2, level: 2, parent: 1, code: "1.1", status: "active"},
		"1.1.c1":    {id: 3, level: 3, parent: 2, code: "1.1.c1", status: "active"},
		"1.1.c1.m1": {id: 4, level: 4, parent: 3, code: "1.1.c1.m1", status: "active"},
		"1.1.c2":    {id: 5, level: 3, parent: 2, code: "1.1.c2", status: "active"},
		"1.2":       {id: 6, level: 2, parent: 1, code: "1.2", status: "active"},
		"1.1.c9":    {id: 7, level: 3, parent: 2, code: "1.1.c9", status: "retired"},
	}
}

type admissionCase struct {
	labels      taxonomy.FrozenLabels
	articles    map[taxonomy.ArticleID]referenceArticle
	predictions map[int64]map[int64]bool
}

func passingAdmissionCase(count int) admissionCase {
	c := admissionCase{articles: map[taxonomy.ArticleID]referenceArticle{}, predictions: map[int64]map[int64]bool{}}
	var labels []taxonomy.LabelArticle
	for i := 1; i <= count; i++ {
		id := taxonomy.ArticleID{Key: fmt.Sprintf("vn:vbpl:c%d", i), Anchor: "dieu-1"}
		text := fmt.Sprintf("synthetic consolidated article %d", i)
		labels = append(labels, taxonomy.LabelArticle{Key: id.Key, Anchor: id.Anchor, OwnTextSHA256: taxonomy.OwnTextSHA256(text), Codes: []string{"1.1.c1.m1"}})
		c.articles[id] = referenceArticle{id: int64(i), text: text}
		c.predictions[int64(i)] = map[int64]bool{4: true}
	}
	c.labels = syntheticReference(labels)
	return c
}

func (c admissionCase) score() inheritanceGate {
	reference := inheritanceReference{loaded: true, present: true, sha256: strings.Repeat("b", 64), labels: c.labels}
	return scoreInheritanceReference(reference, c.articles, c.predictions, admissionNodes())
}

func rowCounts(gate inheritanceGate) [3][2]int {
	var out [3][2]int
	for i, row := range gate.Rows {
		out[i] = [2]int{row.Numerator, row.Denominator}
	}
	return out
}

func TestInheritanceAdmission_ValidReferencePasses(t *testing.T) {
	gate := passingAdmissionCase(100).score()
	if gate.Status != "pass" || gate.Articles != 100 || gate.ReferenceSHA256 == nil || *gate.ReferenceSHA256 != strings.Repeat("b", 64) || rowCounts(gate) != [3][2]int{{100, 100}, {100, 100}, {100, 100}} || !validInheritanceGate(gate) {
		t.Fatalf("gate: %+v", gate)
	}
}

func TestInheritanceAdmission_SeedAgreementWithoutReferenceInsertsNothing(t *testing.T) {
	nodes := admissionNodes()
	byID := map[int64]taxonomyNode{}
	for _, n := range nodes {
		byID[n.id] = n
	}
	var articles []inheritanceArticle
	for i := 1; i <= 101; i++ {
		anchor := fmt.Sprintf("dieu-%d", i)
		articles = append(articles, inheritanceArticle{id: int64(i), doc: 1, anchor: anchor, heading: "same", seeds: []int64{4}})
		target := inheritanceArticle{id: int64(i + 1000), doc: 2, anchor: anchor, heading: "same", consolidated: true}
		if i <= 100 {
			target.seeds = []int64{4}
		}
		articles = append(articles, target)
	}
	result := inheritArticles(articles, map[int64][]int64{2: {1}}, byID)
	if result.gate.Status != "pass" || result.gate.Articles != 100 || len(result.assignments) != 1 {
		t.Fatalf("seed agreement fixture: %+v", result.gate)
	}
	result.gate = scoreInheritanceReference(inheritanceReference{loaded: true}, nil, result.assignments, nodes)
	if result.gate.Status != "unavailable" || result.gate.Reason != "no_reference" || *result.gate.ReferenceSHA256 != "" || !validInheritanceGate(result.gate) {
		t.Fatalf("gate without reference: %+v", result.gate)
	}
	if err := (&loader{}).insertInheritance(context.Background(), result, nodes, "v"); err != nil {
		t.Fatal(err)
	}
}

func TestInheritanceAdmission_RefusesUnavailableOrFailedReference(t *testing.T) {
	for _, tc := range []struct {
		name   string
		count  int
		change func(*admissionCase)
		status string
		reason string
	}{
		{name: "fewer than 100", count: 99, status: "unavailable", reason: "fewer_than_100_articles"},
		{name: "more than 5 percent invalid", count: 100, change: func(c *admissionCase) {
			for i := 0; i < 6; i++ {
				c.labels.Articles[i].OwnTextSHA256 = taxonomy.OwnTextSHA256("changed")
			}
		}, status: "unavailable", reason: "reference_invalid"},
		{name: "failed floor", count: 100, change: func(c *admissionCase) {
			for i := 1; i <= 6; i++ {
				c.predictions[int64(i)] = map[int64]bool{6: true}
			}
		}, status: "fail", reason: "floor_failed"},
		{name: "unavailable row", count: 100, change: func(c *admissionCase) {
			for i := range c.labels.Articles {
				c.labels.Articles[i].Codes = []string{"1.1"}
				c.predictions[int64(i+1)] = map[int64]bool{2: true}
			}
		}, status: "unavailable", reason: "no_predictions"},
		{name: "truth never comes from seeds", count: 100, change: func(c *admissionCase) {
			for i := range c.labels.Articles {
				c.labels.Articles[i].Codes = []string{"1.2"}
			}
		}, status: "fail", reason: "floor_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := passingAdmissionCase(tc.count)
			if tc.change != nil {
				tc.change(&c)
			}
			gate := c.score()
			if gate.Status != tc.status || gate.Reason != tc.reason || !validInheritanceGate(gate) {
				t.Fatalf("gate: %+v", gate)
			}
			result := inheritanceResult{assignments: c.predictions, gate: gate}
			if err := (&loader{}).insertInheritance(context.Background(), result, admissionNodes(), "v"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInheritanceAdmission_InvalidEntriesKeepDenominator(t *testing.T) {
	want := passingAdmissionCase(100).score()
	for _, tc := range []struct {
		name   string
		change func(*admissionCase)
	}{
		{"text", func(c *admissionCase) { c.labels.Articles[0].OwnTextSHA256 = taxonomy.OwnTextSHA256("changed") }},
		{"retired code", func(c *admissionCase) { c.labels.Articles[0].Codes = []string{"1.1.c1.m1", "1.1.c9"} }},
		{"unknown code", func(c *admissionCase) { c.labels.Articles[0].Codes = []string{"1.1.c1.m1", "9.9"} }},
		{"no node below level 2", func(c *admissionCase) {
			c.labels.Articles[0].Codes, c.labels.Articles[0].NoNode = []string{"1.1.c1.m1"}, true
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := passingAdmissionCase(100)
			tc.change(&c)
			gate := c.score()
			counts := rowCounts(gate)
			if tc.name == "no node below level 2" {
				if counts != [3][2]int{{99, 100}, {99, 99}, {99, 99}} {
					t.Fatalf("rows %v", counts)
				}
				return
			}
			for i := range counts {
				if counts[i][1] != want.Rows[i].Denominator || counts[i][0] != want.Rows[i].Numerator-1 {
					t.Fatalf("rows %v, want denominators of %v and one fewer hit", counts, rowCounts(want))
				}
			}
			if gate.Status != "pass" || gate.Articles != 100 {
				t.Fatalf("one invalid entry changed availability: %+v", gate)
			}
		})
	}
}

func TestInheritanceAdmission_EveryEntryCountsInDenominators(t *testing.T) {
	c := passingAdmissionCase(100)
	for i := 0; i < 5; i++ {
		delete(c.articles, taxonomy.ArticleID{Key: c.labels.Articles[i].Key, Anchor: c.labels.Articles[i].Anchor})
	}
	c.predictions[6] = map[int64]bool{6: true}
	gate := c.score()
	if rowCounts(gate) != [3][2]int{{94, 100}, {94, 100}, {94, 100}} || gate.Status != "fail" || gate.Reason != "floor_failed" || !validInheritanceGate(gate) {
		t.Fatalf("rows %v gate %+v", rowCounts(gate), gate)
	}
}

func TestInheritanceAdmission_DeeperRowsCountWhereEitherSideHasANode(t *testing.T) {
	c := passingAdmissionCase(100)
	delete(c.predictions, 1)
	c.labels.Articles[1].Codes, c.predictions[2] = []string{"1.1"}, map[int64]bool{2: true}
	c.labels.Articles[2].NoNode, c.labels.Articles[2].Codes = true, []string{"1.1"}
	c.predictions[4] = map[int64]bool{4: true, 5: true}
	gate := c.score()
	if rowCounts(gate) != [3][2]int{{99, 100}, {97, 99}, {98, 100}} || gate.Status != "pass" {
		t.Fatalf("rows %v gate %+v", rowCounts(gate), gate)
	}
}

func TestInheritanceAdmission_FiveInvalidPercentStillScores(t *testing.T) {
	c := passingAdmissionCase(100)
	for i := 0; i < 5; i++ {
		c.labels.Articles[i].OwnTextSHA256 = taxonomy.OwnTextSHA256("changed")
	}
	gate := c.score()
	if gate.Status != "pass" || rowCounts(gate) != [3][2]int{{95, 100}, {95, 100}, {95, 100}} {
		t.Fatalf("gate: %+v", gate)
	}
}

func TestInheritanceAdmission_RequiresLoadedUnchangedReference(t *testing.T) {
	if _, err := (&loader{}).admittedInheritance(context.Background(), TaxonomyInput{}, admissionNodes()); err == nil || !strings.Contains(err.Error(), "not loaded") {
		t.Fatalf("got %v", err)
	}
	dir := t.TempDir()
	writeReference(t, dir, syntheticReference(oneReferenceArticle("dieu-1")))
	input, err := TaxonomyInput{}.WithInheritanceReference(os.DirFS(dir), "taxonomy-inheritance.json")
	if err != nil {
		t.Fatal(err)
	}
	writeReference(t, dir, syntheticReference(oneReferenceArticle("dieu-2")))
	if _, err = (&loader{}).admittedInheritance(context.Background(), input, admissionNodes()); err == nil || !strings.Contains(err.Error(), "bytes changed") {
		t.Fatalf("got %v", err)
	}
}
