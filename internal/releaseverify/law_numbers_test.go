package releaseverify

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLawManifest_RejectsNullRecipes(t *testing.T) {
	for _, name := range []string{"dense", "chunk", "lexical", "retrieval"} {
		t.Run(name, func(t *testing.T) {
			var manifest map[string]any
			if err := json.Unmarshal(testManifest(t), &manifest); err != nil {
				t.Fatal(err)
			}
			manifest["recipes"].(map[string]any)[name] = nil
			data, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = parseManifest(data, Law, "vn", "20990101_1"); err == nil {
				t.Fatal("accepted null recipe")
			}
		})
	}
}

func TestLawManifest_ChunkDepth(t *testing.T) {
	for _, tc := range []struct {
		arrays int
		accept bool
	}{{63, true}, {64, false}} {
		var manifest map[string]json.RawMessage
		if err := json.Unmarshal(testManifest(t), &manifest); err != nil {
			t.Fatal(err)
		}
		var recipes map[string]json.RawMessage
		if err := json.Unmarshal(manifest["recipes"], &recipes); err != nil {
			t.Fatal(err)
		}
		recipes["chunk"] = json.RawMessage(`{"nested":` + strings.Repeat("[", tc.arrays) + `0` + strings.Repeat("]", tc.arrays) + `}`)
		manifest["recipes"], _ = json.Marshal(recipes)
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = parseManifest(data, Law, "vn", "20990101_1"); (err == nil) != tc.accept {
			t.Errorf("arrays=%d error=%v", tc.arrays, err)
		}
	}
}

func TestLawManifest_RejectsInadmissibleRecipeNumbers(t *testing.T) {
	for _, name := range []string{"dense", "chunk", "lexical", "retrieval"} {
		t.Run(name, func(t *testing.T) {
			var manifest map[string]any
			if err := json.Unmarshal(testManifest(t), &manifest); err != nil {
				t.Fatal(err)
			}
			recipes := manifest["recipes"].(map[string]any)
			recipes[name].(map[string]any)["large"] = json.Number(strings.Repeat("9", 401))
			data, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = parseManifest(data, Law, "vn", "20990101_1"); err == nil {
				t.Fatal("accepted inadmissible recipe")
			}
		})
	}
}
