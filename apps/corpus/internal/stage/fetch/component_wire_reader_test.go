package fetch

import "testing"

func TestCommittedComponentWire_ValidatesLineage(t *testing.T) {
	r := componentLineageFixture(t, "html_transcription", "not_selected", "", "")
	e := committedComponentEvidence{dir: r.dir, manifestHash: r.manifestHash, key: r.key, snapshot: r.snapshot, itemRecipe: r.itemRecipe, fetchHash: r.fetchHash, inputHash: r.inputHash, document: r.document}
	result, err := admitCommittedComponent(e)
	if err != nil || result == nil || len(result.members.text) == 0 {
		t.Fatalf("valid committed wire: %v", err)
	}
	e.inputHash = "wrong"
	if _, err = admitCommittedComponent(e); err == nil {
		t.Fatal("accepted wrong committed input")
	}
}
