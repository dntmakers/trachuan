package ocr

import "testing"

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
