package build

import (
	"bytes"
	"encoding/json"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/testfixture"
)

func TestDecodeBuildRecipe_BindsQueryHash(t *testing.T) {
	reference, candidate := testfixture.ListedPairs(t)
	ranking, err := json.Marshal(bootstrapRetrievalRecipe())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		pair  embedding.Pair
		other string
	}{
		{"reference", reference, candidate.Hashes().Query},
		{"candidate", candidate, reference.Hashes().Query},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own := tc.pair.Hashes()
			for _, hash := range []string{own.Query, tc.other, own.Document, "", "wrong"} {
				build := buildRecipe()
				build.Parameters["dense_recipe"] = testfixture.DenseFor(tc.pair.Document, tc.pair.Query)
				build.Parameters["query_recipe_hash"] = hash
				raw, err := json.Marshal(build)
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err = decodeBuildRecipe(raw); (err == nil) != (hash == own.Query) {
					t.Errorf("query hash %q: %v", hash, err)
				}
				if validBuildVersions(map[string]json.RawMessage{"recipe": raw, "retrieval_recipe": ranking}) != (tc.name == "reference" && hash == own.Query) {
					t.Errorf("query hash %q has the wrong build verdict", hash)
				}
			}
		})
	}
}

func TestValidBuildVersions_RejectsDecimalIntegerParameters(t *testing.T) {
	raw, err := json.Marshal(buildRecipe())
	if err != nil {
		t.Fatal(err)
	}
	ranking, err := json.Marshal(bootstrapRetrievalRecipe())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, old, replacement string }{
		{"schema", `"schema_version":2`, `"schema_version":2.0`},
		{"loader", `"loader_version":2`, `"loader_version":2e0`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := bytes.Replace(raw, []byte(tc.old), []byte(tc.replacement), 1)
			if bytes.Equal(bad, raw) {
				t.Fatal("missing field")
			}
			if validBuildVersions(map[string]json.RawMessage{"recipe": bad, "retrieval_recipe": ranking}) {
				t.Fatal("accepted decimal integer")
			}
		})
	}
}
