package relate

import (
	"encoding/json"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestRecipeV6(t *testing.T) {
	snapshot := stage.Snapshot{SourceList: json.RawMessage(`{"relation_codes":{"10":{"kind":"amends_supplements"}}}`)}
	list, err := source.Parse(snapshot.SourceList)
	if err != nil {
		t.Fatal(err)
	}
	want := stage.RecipeHash("relate", "vbpl-relations/1", "chinhphu-empty/1", list.RelationCodesHash(), "text_rules:vn-targets/6", list.CentralIssuersHash(), "document-number/3")
	if got := NewV6().Recipe(snapshot); got != want {
		t.Fatalf("recipe=%s want=%s", got, want)
	}
}
