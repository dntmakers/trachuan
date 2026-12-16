package evaluation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreviousRecipe_RejectsInexactNumbers(t *testing.T) {
	base := string(decisionReport(t, nil))
	bad := strings.Replace(base, `"lexical_weight":0.5`, `"lexical_weight":0.50000000000000001`, 1)
	if bad == base {
		t.Fatal("missing weight")
	}
	if _, err := ParseDecisionReport([]byte(bad)); err == nil {
		t.Error("report accepted inexact weight")
	}
	previous, err := ParseDecisionReport([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	metadata := `{"country":"vn","rel":"20990101_1","retrieval_recipe":` + string(previous.RetrievalRecipe) + `}`
	bad = strings.Replace(metadata, `"lexical_weight":0.5`, `"lexical_weight":0.50000000000000001`, 1)
	if bad == metadata {
		t.Fatal("missing metadata weight")
	}
	path := filepath.Join(t.TempDir(), "metadata.json")
	if err = os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	if err = readPreviousRecipe(&previous, path); err == nil {
		t.Fatal("metadata accepted inexact weight")
	}
}
