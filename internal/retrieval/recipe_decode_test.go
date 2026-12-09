package retrieval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type sharedPolicyCase struct {
	Name   string `json:"name"`
	Recipe string `json:"recipe"`
	Accept bool   `json:"accept"`
	Decode bool   `json:"decode"`
}

func sharedPolicyCases(t *testing.T) []sharedPolicyCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "testdata", "recipes", "retrieval.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []sharedPolicyCase
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no shared retrieval recipe cases")
	}
	return cases
}

func TestDecodeRecipe_SharedCasesAcceptExactlyTheSupportedPolicies(t *testing.T) {
	for _, tc := range sharedPolicyCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			recipe, err := DecodeRecipe([]byte(tc.Recipe))
			if got := err == nil && recipe.Supported(); got != tc.Accept {
				t.Fatalf("accepted %t (decode error %v), want %t", got, err, tc.Accept)
			}
			if (err == nil) != tc.Decode {
				t.Fatalf("decoded %t (%v), shared case says %t", err == nil, err, tc.Decode)
			}
		})
	}
}

func TestDecodeRecipe_SharedCasesPinTheCompiledPolicies(t *testing.T) {
	want := map[string]Recipe{}
	for _, recipe := range SupportedRecipes() {
		want["recipe "+string(rune('0'+recipe.Version))+" "+recipe.Abstention.Status] = recipe
	}
	for _, tc := range sharedPolicyCases(t) {
		recipe, ok := want[tc.Name]
		if !ok {
			continue
		}
		raw, err := recipe.JSON()
		if err != nil || string(raw) != tc.Recipe || !tc.Accept {
			t.Fatalf("%s: compiled JSON %s, shared case %s", tc.Name, raw, tc.Recipe)
		}
		delete(want, tc.Name)
	}
	if len(want) != 0 {
		t.Fatalf("shared cases miss %v", want)
	}
}

func TestDecodeRecipe_RoundTripsCalibratedPolicies(t *testing.T) {
	threshold := 0.25
	for _, recipe := range SupportedRecipes() {
		recipe.Abstention.Threshold, recipe.Abstention.CalibrationSHA256 = &threshold, strings.Repeat("b", 64)
		raw, err := recipe.JSON()
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := DecodeRecipe(raw)
		if err != nil || decoded.Hash() != recipe.Hash() || decoded.Abstention.Threshold == nil || *decoded.Abstention.Threshold != threshold {
			t.Fatalf("version %d status %s: %+v %v", recipe.Version, recipe.Abstention.Status, decoded, err)
		}
	}
	raw, err := Recipe5().JSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{append(raw, ` {}`...), raw[:len(raw)-1], []byte(strings.Replace(string(raw), "vn-restore/1", "vn-restore/1\xff", 1))} {
		if _, err = DecodeRecipe(bad); err == nil {
			t.Fatalf("decoded %q", bad)
		}
	}
}
