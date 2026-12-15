package releaseverify

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestFrameworksManifest_RetrievalFour(t *testing.T) {
	data, err := os.ReadFile("../../deploy/github/testdata/frameworks-recipe-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures struct {
		Four struct {
			Measured map[string]string `json:"measured_json"`
		} `json:"retrieval_four"`
	}
	if err = json.Unmarshal(data, &fixtures); err != nil || fixtures.Four.Measured["valid"] == "" || len(fixtures.Four.Measured) < 10 {
		t.Fatal("missing retrieval fixtures", err)
	}
	raw, err := os.ReadFile("testdata/frameworks-valid.json")
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var manifest map[string]any
	if err = dec.Decode(&manifest); err != nil {
		t.Fatal(err)
	}
	for name, recipe := range fixtures.Four.Measured {
		t.Run(name, func(t *testing.T) {
			var value map[string]any
			decoder := json.NewDecoder(bytes.NewReader([]byte(recipe)))
			decoder.UseNumber()
			if err := decoder.Decode(&value); err != nil {
				t.Fatal(err)
			}
			manifest["recipes"].(map[string]any)["retrieval"] = value
			encoded, err := canonical(manifest)
			if err != nil {
				t.Fatal(err)
			}
			_, err = parseManifest(encoded, Frameworks, "", "20990101")
			if (err == nil) != (name == "valid") {
				t.Fatalf("manifest acceptance: %v", err)
			}
		})
	}
}
