package build

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestDecodeStepManifest_RejectsDecimalEvaluateInteger(t *testing.T) {
	raw, err := json.Marshal(manifest{Recipe: stepRecipe("evaluate")})
	if err != nil {
		t.Fatal(err)
	}
	bad := bytes.Replace(raw, []byte(`"limit":8`), []byte(`"limit":8.0`), 1)
	if bytes.Equal(raw, bad) {
		t.Fatal("missing limit")
	}
	var value manifest
	if err = decodeStepManifest(bad, &value, "evaluate", nil); err == nil {
		t.Fatal("accepted decimal integer")
	}
}
