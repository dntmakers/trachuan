package ocr

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestResultPageNumbers_RejectsRefusal(t *testing.T) {
	data := `{"stop_reason":"refusal","content":[{"type":"text","text":"{\"coverage\":[{\"page\":1}],\"findings\":[]}"}]}`
	if err := validateMessagePages([]byte(data)); err == nil {
		t.Fatal("accepted refusal")
	}
}

func TestResultPageNumbers_AllowsThinkingBlock(t *testing.T) {
	data := `{"stop_reason":"end_turn","content":[{"type":"thinking"},{"type":"text","text":"{\"coverage\":[{\"page\":1}],\"findings\":[]}"}]}`
	if err := validateMessagePages([]byte(data)); err != nil {
		t.Fatal(err)
	}
}

func TestResultPageNumbers_RejectsNonPositive(t *testing.T) {
	for _, data := range []string{`{"coverage":[{"page":0}],"findings":[]}`, `{"coverage":[{"page":1}],"findings":[{"page":-1}]}`, `{"coverage":[{"page":0,"page":1}],"findings":[]}`} {
		if err := validateResultPages([]byte(data)); err == nil {
			t.Errorf("accepted invalid page: %s", data)
		}
	}
	if err := validateResultPages([]byte(`{"coverage":[{"page":1}],"findings":[{"page":2}]}`)); err != nil {
		t.Fatal(err)
	}
}

func validateRecipe(instruction, schema string) error {
	a := sha256.Sum256([]byte(instruction))
	b := sha256.Sum256([]byte(schema))
	return validateRecipeDigests(hex.EncodeToString(a[:]), hex.EncodeToString(b[:]))
}

func TestRecipe_RejectsChangedVersionContent(t *testing.T) {
	if err := validateRecipe(Instruction, Schema); err != nil {
		t.Fatal(err)
	}
	if err := validateRecipe(Instruction+" changed", Schema); err == nil {
		t.Fatal("accepted altered instruction")
	}
	if err := validateRecipe(Instruction, Schema+" "); err == nil {
		t.Fatal("accepted altered schema")
	}
}

func TestSchema_NoUnsupportedNumericBounds(t *testing.T) {
	var root any
	if err := json.Unmarshal([]byte(Schema), &root); err != nil {
		t.Fatal(err)
	}
	var walk func(any)
	walk = func(value any) {
		switch v := value.(type) {
		case map[string]any:
			for k, x := range v {
				if k == "minimum" || k == "maximum" {
					t.Errorf("unsupported numeric bound %q", k)
				}
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(root)
}
