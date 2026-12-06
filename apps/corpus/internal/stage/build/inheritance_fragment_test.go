package build

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

const syntheticFragmentText = "Điều 1. Hiệu lực\nVăn bản này có hiệu lực kể từ ngày 1 tháng 1 năm 2099."

func useFragmentText(c *admissionCase, entry int, labelMatches bool) taxonomy.ArticleID {
	label := &c.labels.Articles[entry]
	id := taxonomy.ArticleID{Key: label.Key, Anchor: label.Anchor}
	article := c.articles[id]
	article.text = syntheticFragmentText
	c.articles[id] = article
	if labelMatches {
		label.OwnTextSHA256 = taxonomy.OwnTextSHA256(syntheticFragmentText)
	}
	return id
}

func TestInheritanceAdmission_FragmentsLeaveGatedCohort(t *testing.T) {
	if !taxonomy.IsFragment(syntheticFragmentText) || taxonomy.IsFragment("synthetic consolidated article 1") {
		t.Fatal("fragment fixture does not follow the fragment rule")
	}
	c := passingAdmissionCase(100)
	first := useFragmentText(&c, 0, true)
	second := useFragmentText(&c, 1, true)
	c.predictions[2] = map[int64]bool{6: true}
	useFragmentText(&c, 2, false)
	gate := c.score()
	if rowCounts(gate) != [3][2]int{{97, 98}, {97, 98}, {97, 98}} {
		t.Fatalf("gated rows %v", rowCounts(gate))
	}
	if gate.AllEntryRows == nil || gate.ExcludedFragments == nil {
		t.Fatalf("missing all-entry metrics: %+v", gate)
	}
	all := inheritanceGate{Rows: *gate.AllEntryRows}
	if rowCounts(all) != [3][2]int{{98, 100}, {98, 100}, {98, 100}} {
		t.Fatalf("all-entry rows %v", rowCounts(all))
	}
	if fragments := *gate.ExcludedFragments; len(fragments) != 2 || fragments[0] != first || fragments[1] != second {
		t.Fatalf("excluded fragments %v", fragments)
	}
	if gate.Status != "pass" || gate.Articles != 100 || !validInheritanceGate(gate) {
		t.Fatalf("gate %+v", gate)
	}
	data, err := json.Marshal(gate)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"all_entry_rows":[`, `"excluded_fragments":[{"document_key":"vn:vbpl:c1","anchor":"dieu-1"}`} {
		if !strings.Contains(string(data), key) {
			t.Fatalf("record %s lacks %s", data, key)
		}
	}
}

func TestInheritanceAdmission_FragmentFloorUsesGatedCohort(t *testing.T) {
	c := passingAdmissionCase(100)
	for i := 0; i < 6; i++ {
		useFragmentText(&c, i, true)
		c.predictions[int64(i+1)] = map[int64]bool{6: true}
	}
	gate := c.score()
	all := inheritanceGate{Rows: *gate.AllEntryRows}
	if gate.Status != "pass" || rowCounts(gate)[0] != [2]int{94, 94} || rowCounts(all)[0] != [2]int{94, 100} || all.Rows[0].Status != "fail" {
		t.Fatalf("gate %+v all %+v", gate, all.Rows)
	}
}

func TestInheritanceAdmission_MultiFamilyFragmentVerifies(t *testing.T) {
	c := passingAdmissionCase(100)
	useFragmentText(&c, 0, true)
	c.predictions[1] = map[int64]bool{4: true, 6: true}
	gate := c.score()
	all := inheritanceGate{Rows: *gate.AllEntryRows}
	if rowCounts(all)[0] != [2]int{100, 101} || rowCounts(gate)[0] != [2]int{99, 99} || !validInheritanceGate(gate) {
		t.Fatalf("gated %v all %v valid %t", rowCounts(gate), rowCounts(all), validInheritanceGate(gate))
	}
}

func TestInheritanceAdmission_AbsentReferenceRecordsEmptyCohorts(t *testing.T) {
	gate := scoreInheritanceReference(inheritanceReference{loaded: true}, nil, nil, admissionNodes())
	data, err := json.Marshal(gate)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"excluded_fragments":[]`) || !strings.Contains(string(data), `"all_entry_rows":[`) || !validInheritanceGate(gate) {
		t.Fatalf("absent reference record %s", data)
	}
}
