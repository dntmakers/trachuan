package ocr

import (
	"encoding/json"
	"testing"
)

func TestAgentMerge_PhysicalPagesAndEqualFindings(t *testing.T) {
	pages := []Page{{Text: "alpha"}, {Text: "beta"}}
	batches := []agentBatch{{Batch: 1, Pages: []agentBatchPage{{PhysicalPage: 1}}}, {Batch: 2, Pages: []agentBatchPage{{PhysicalPage: 2}}}}
	replies := [][]byte{
		[]byte(`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"article_label","ocr":"alpha","pdf":"alpha","note":"n","affects_structure":"not_applicable"}]}`),
		[]byte(`{"wrong_document":true,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`),
	}
	result, err := mergeAgentReplies(batches, replies, pages)
	if err != nil || result.Verdict != "rejected" || result.DroppedEqual != 1 || len(result.Coverage) != 2 || result.Coverage[1].Page != 2 {
		t.Fatalf("result=%+v error=%v", result, err)
	}
}

func TestAgentMerge_AppliesMissingThresholdAcrossEdition(t *testing.T) {
	pages := make([]Page, 11)
	batches := []agentBatch{{Batch: 1}, {Batch: 2}}
	coverage := [][]checkCoverage{make([]checkCoverage, 8), make([]checkCoverage, 3)}
	for i := range pages {
		pages[i] = Page{Text: "text"}
		batch := i / 8
		local := i % 8
		batches[batch].Pages = append(batches[batch].Pages, agentBatchPage{PhysicalPage: i + 1})
		coverage[batch][local] = checkCoverage{Page: local + 1, Readable: true}
	}
	build := func(secondMissing bool) [][]byte {
		coverage[0][0].MissingText = true
		findings := [][]checkFinding{{{Page: 1, Kind: "missing_text", OCR: "", PDF: "missing", Note: "n", AffectsStructure: "no"}}, {}}
		if secondMissing {
			coverage[1][0].MissingText = true
			findings[1] = append(findings[1], checkFinding{Page: 1, Kind: "missing_text", OCR: "", PDF: "missing", Note: "n", AffectsStructure: "no"})
		}
		var replies [][]byte
		for i := range coverage {
			raw, err := json.Marshal(struct {
				WrongDocument bool            `json:"wrong_document"`
				Coverage      []checkCoverage `json:"coverage"`
				Findings      []checkFinding  `json:"findings"`
			}{false, coverage[i], findings[i]})
			if err != nil {
				t.Fatal(err)
			}
			replies = append(replies, raw)
		}
		return replies
	}
	for _, tc := range []struct {
		second  bool
		verdict string
	}{{false, "flagged"}, {true, "rejected"}} {
		result, err := mergeAgentReplies(batches, build(tc.second), pages)
		if err != nil || result.Verdict != tc.verdict {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	}
}
