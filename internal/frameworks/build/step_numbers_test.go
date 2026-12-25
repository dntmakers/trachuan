package build

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/stretchr/testify/require"
)

func TestStoredSteps_ExactNumbers(t *testing.T) {
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"} {
		t.Run(step, func(t *testing.T) {
			base := t.TempDir()
			dir := filepath.Join(base, step)
			require.NoError(t, os.Mkdir(dir, 0700))
			value := recipe{Name: step, Version: 1, Parameters: map[string]any{"forms": map[string]any{"citation_max_bytes": json.Number("64.00000000000000001")}}}
			original := recipe{Name: step, Version: 1, Parameters: map[string]any{"forms": map[string]any{"citation_max_bytes": 64}}}
			require.NoError(t, writeFile(dir, "a", nil))
			require.NoError(t, writeJSON(dir, "manifest.json", manifest{Recipe: value, Outputs: map[string]string{"a": digest(nil)}}))
			if validate(dir, original, nil) == nil {
				t.Error("validated altered step")
			}
			if new(runState).validateStep(base, step, original, nil) == nil {
				t.Error("resumed altered step")
			}
			if new(runState).capturePublished(base, step, original, nil) == nil {
				t.Error("captured altered step")
			}
		})
	}
}

func TestBuildRecipeReader(t *testing.T) {
	testfixture.CheckRecipeReader(t, false, func(t *testing.T, set testfixture.RecipeSet, name string, v int) error {
		switch name {
		case "dense", "lexical", "retrieval":
			expected := buildRecipe()
			if name == "retrieval" && v == 4 {
				expected = expectedFourBuild([][2]string{{"fw-alpha", "fw-alpha"}})
			}
			expected.Parameters["dense_recipe"] = set["dense"]
			expected.Parameters["lexical_recipe"] = set["lexical"]
			raw, err := json.Marshal(expected)
			require.NoError(t, err)
			hash, err := json.Marshal(strings.Repeat("a", 64))
			require.NoError(t, err)
			if !validBuildVersions(map[string]json.RawMessage{"recipe": raw, "retrieval_recipe": set["retrieval"], "calibration_sha256": hash}) {
				return fmt.Errorf("invalid build recipe")
			}
			return nil
		default:
			raw, err := json.Marshal(map[string]json.RawMessage{"recipe": set[name]})
			require.NoError(t, err)
			_, err = (&runState{parserTable: parse.Default()}).captureBytes(t.TempDir(), name, raw)
			return err
		}
	})
}
