package build

import (
	"bytes"
	"encoding/json"
	"testing"
)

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
