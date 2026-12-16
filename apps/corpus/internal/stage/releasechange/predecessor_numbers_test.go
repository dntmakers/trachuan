package releasechange

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestCapsuleManifest_AdmitsRecipeDepth64(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/testdata/release-manifests/law/recipe-depth-64.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parseCapsuleManifest(data, "vn", "20990102_1"); err != nil {
		t.Fatal(err)
	}
}

func TestCapsuleManifest_AdmitsLargeIntegerOutsideRecipe(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/testdata/release-manifests/law/recipe-depth-64.json")
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	var recipes map[string]json.RawMessage
	if err = json.Unmarshal(fields["recipes"], &recipes); err != nil {
		t.Fatal(err)
	}
	recipes["chunk"] = json.RawMessage(`{"version":1}`)
	fields["recipes"], err = json.Marshal(recipes)
	if err != nil {
		t.Fatal(err)
	}
	fields["outside"] = json.RawMessage(strings.Repeat("9", 4301))
	data, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parseCapsuleManifest(data, "vn", "20990102_1"); err != nil {
		t.Fatal(err)
	}
}

func TestCapsuleManifest_RejectsDepthOutsideAndInsideRecipe(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/testdata/release-manifests/law/recipe-depth-64.json")
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	var recipes map[string]json.RawMessage
	if err = json.Unmarshal(fields["recipes"], &recipes); err != nil {
		t.Fatal(err)
	}
	recipes["chunk"] = json.RawMessage(`{"version":1}`)
	fields["recipes"], err = json.Marshal(recipes)
	if err != nil {
		t.Fatal(err)
	}
	fields["outside"] = json.RawMessage(strings.Repeat("[", 66) + "0" + strings.Repeat("]", 66))
	bad, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parseCapsuleManifest(bad, "vn", "20990102_1"); err == nil {
		t.Fatal("accepted excessive non-recipe depth")
	}
	delete(fields, "outside")
	recipes["chunk"] = json.RawMessage(`{"nested":` + strings.Repeat("[", 64) + "0" + strings.Repeat("]", 64) + `}`)
	fields["recipes"], err = json.Marshal(recipes)
	if err != nil {
		t.Fatal(err)
	}
	bad, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parseCapsuleManifest(bad, "vn", "20990102_1"); err == nil {
		t.Fatal("accepted excessive recipe depth")
	}
}

func TestPredecessorRecipeComparison_RejectsRoundedNumbers(t *testing.T) {
	if predecessorRecipesEqual([]byte(`{"threshold":9007199254740992.0}`), []byte(`{"threshold":9007199254740993}`)) {
		t.Fatal("accepted unequal exact numbers")
	}
}
