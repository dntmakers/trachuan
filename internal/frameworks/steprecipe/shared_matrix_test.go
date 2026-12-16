package steprecipe_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/frameworks/testfixture"
)

func TestSharedRecipeMatrix(t *testing.T) {
	path := filepath.Join("..", "..", "..", "deploy", "github", "testdata", "frameworks-recipe-vectors.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]json.RawMessage
	if decodeErr := json.Unmarshal(data, &file); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if len(file["step_cases"]) == 0 && os.Getenv("UPDATE_FRAMEWORKS_RECIPE_VECTORS") != "1" {
		t.Fatal("shared step cases missing")
	}
	generated, err := json.Marshal(testfixture.RecipeMatrix(t))
	if err != nil {
		t.Fatal(err)
	}
	steps, err := json.Marshal(stepCases(t))
	if err != nil {
		t.Fatal(err)
	}
	numbers, err := json.Marshal(testfixture.NumberCases(t))
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("UPDATE_FRAMEWORKS_RECIPE_VECTORS") == "1" {
		file["recipe_matrix"] = generated
		file["number_cases"] = numbers
		file["step_cases"] = steps
		updated, indentErr := json.MarshalIndent(file, "", "  ")
		if indentErr != nil {
			t.Fatal(indentErr)
		}
		tmp, createErr := os.CreateTemp("", "frameworks-recipe-vectors-*.json")
		if createErr != nil {
			t.Fatal(createErr)
		}
		defer func() { _ = os.Remove(tmp.Name()) }()
		if _, writeErr := tmp.Write(append(updated, '\n')); writeErr != nil {
			t.Fatal(writeErr)
		}
		if closeErr := tmp.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if renameErr := os.Rename(tmp.Name(), path); renameErr != nil {
			t.Fatal(renameErr)
		}
	}
	var stepCasesFromFile []stepCase
	if decodeErr := json.Unmarshal(file["step_cases"], &stepCasesFromFile); decodeErr != nil {
		t.Fatal("missing step cases; regenerate recipe vectors")
	}
	actualSteps, err := json.Marshal(stepCasesFromFile)
	if err != nil || !bytes.Equal(actualSteps, steps) {
		t.Fatal("step cases differ from Go generator")
	}
	for _, tc := range stepCasesFromFile {
		t.Run("steps/"+tc.Name, func(t *testing.T) {
			if got := stepVerdict(tc.Kind, []byte(tc.Recipe)); got != tc.Valid {
				t.Fatalf("Go verdict = %t, want %t", got, tc.Valid)
			}
		})
	}
	var numberCases []testfixture.NumberCase
	if decodeErr := json.Unmarshal(file["number_cases"], &numberCases); decodeErr != nil {
		t.Fatal("missing number cases; run UPDATE_FRAMEWORKS_RECIPE_VECTORS=1 go test ./internal/frameworks/steprecipe -run TestSharedRecipeMatrix")
	}
	numberActual, err := json.Marshal(numberCases)
	if err != nil || !bytes.Equal(numberActual, numbers) {
		t.Fatal("number cases differ from Go generator")
	}
	for _, tc := range numberCases {
		t.Run("numbers/"+tc.Name, func(t *testing.T) {
			if got := testfixture.NumberVerdict(t, tc); got != tc.Valid {
				t.Fatalf("Go verdict = %t, want %t", got, tc.Valid)
			}
		})
	}
	var cases []testfixture.MatrixCase
	if decodeErr := json.Unmarshal(file["recipe_matrix"], &cases); decodeErr != nil {
		t.Fatal("missing recipe matrix; run UPDATE_FRAMEWORKS_RECIPE_VECTORS=1 go test ./internal/frameworks/steprecipe -run TestSharedRecipeMatrix")
	}
	actual, err := json.Marshal(cases)
	if err != nil || !bytes.Equal(actual, generated) {
		t.Fatal("recipe matrix differs from Go generator")
	}
	var draft any
	for _, tc := range cases {
		if tc.Kind == "draft" && tc.Valid {
			if err := json.Unmarshal([]byte(tc.Recipe), &draft); err != nil {
				t.Fatal(err)
			}
		}
	}
	if draft == nil {
		t.Fatal("valid draft missing")
	}
	var reference struct {
		Draft string `json:"draft_json"`
	}
	if err := json.Unmarshal(file["retrieval_four"], &reference); err != nil {
		t.Fatal(err)
	}
	var referenceDraft map[string]json.RawMessage
	if err := json.Unmarshal([]byte(reference.Draft), &referenceDraft); err != nil {
		t.Fatal(err)
	}
	if !exactjson.MatchesJSON(referenceDraft["abstention"], draft.(map[string]any)["abstention"]) {
		t.Fatal("generated draft differs from Go build fixture")
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if tc.Kind == "draft" {
				if exactjson.MatchesJSON([]byte(tc.Recipe), draft) != tc.Valid {
					t.Fatal("draft differs from Go build contract")
				}
				return
			}
			version := tc.Version
			if version != 4 {
				version = 2
			}
			set := testfixture.RecipeFixture(t, "retrieval", version)
			kind := strings.TrimSuffix(tc.Kind, "_pair")
			set[kind] = json.RawMessage(tc.Recipe)
			_, err := steprecipe.DecodeIndex(set["dense"], set["lexical"], set["retrieval"])
			want := tc.Valid
			if (err == nil) != want {
				t.Fatalf("Go reader validity = %t, want %t", err == nil, want)
			}
		})
	}
}
