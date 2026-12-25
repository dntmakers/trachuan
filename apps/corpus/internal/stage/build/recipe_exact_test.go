package build

import (
	"bytes"
	"encoding/json"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/retrieval"
)

func TestRecordRecipeHash_RejectsInexactNumbers(t *testing.T) {
	s := New(Config{})
	snapshot := stage.Snapshot{SourceList: []byte(`{}`)}
	raw, err := json.Marshal(retrieval.Recipe3())
	if err != nil {
		t.Fatal(err)
	}
	bad := bytes.Replace(raw, []byte(`"lexical_weight":0.5`), []byte(`"lexical_weight":0.50000000000000001`), 1)
	if bytes.Equal(raw, bad) {
		t.Fatal("missing weight")
	}
	if _, err = s.recordRecipeHash(snapshot, bad, 9, "knowledge/1", s.recipeForRetrieval(snapshot, retrieval.Recipe3())); err == nil {
		t.Fatal("accepted inexact weight")
	}
}
