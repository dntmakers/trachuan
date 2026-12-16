package evaluation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecodeReport_PreservesUnconsumedCalibrationNumbers(t *testing.T) {
	if _, err := DecodeReport([]byte(`{"calibration":{"primary_threshold":1e400}}`)); err != nil {
		t.Fatalf("refused admissible unconsumed calibration value: %v", err)
	}
	previous := decisionReport(t, func(report map[string]any) {
		report["calibration"] = json.RawMessage(`{"primary_threshold":1e400,"merge_siblings":true}`)
	})
	if _, err := ParseDecisionReport(previous); err != nil {
		t.Fatalf("previous report refused admissible calibration value: %v", err)
	}
}

func TestDecodeCalibration_OnlyChecksConsumedThresholdExactly(t *testing.T) {
	if _, err := DecodeCalibration([]byte(`{"threshold":0.50000000000000001}`)); err == nil {
		t.Fatal("accepted inexact consumed threshold")
	}
	for _, bad := range []string{`{"é":1}`, `{"unknown":` + strings.Repeat("9", 401) + `}`, `{"x":1,"X":2}`} {
		if _, err := DecodeCalibration([]byte(bad)); err == nil {
			t.Error("accepted inadmissible calibration field")
		}
	}
	for _, name := range []string{"primary_threshold", "additional_threshold"} {
		if _, err := DecodeCalibration([]byte(`{"` + name + `":0.50000000000000001}`)); err != nil {
			t.Errorf("refused unconsumed %s: %v", name, err)
		}
	}
}

func TestDecodeReport_RejectsMismatchedCalibrationThreshold(t *testing.T) {
	data := decisionReport(t, func(report map[string]any) { report["calibration"] = map[string]any{"threshold": 123.0} })
	if _, err := DecodeReport(data); err == nil {
		t.Fatal("accepted calibration threshold differing from recipe")
	}
}

func TestDecodeReport_RejectsInexactCalibrationThreshold(t *testing.T) {
	data := []byte(`{"calibration":{"threshold":0.50000000000000001}}`)
	if _, err := DecodeReport(data); err == nil {
		t.Fatal("report accepted inexact calibration threshold")
	}
}

func TestDecodeReport_RejectsInexactRecipe(t *testing.T) {
	base := string(decisionReport(t, nil))
	bad := strings.Replace(base, `"lexical_weight":0.5`, `"lexical_weight":0.50000000000000001`, 1)
	if bad == base {
		t.Fatal("missing weight")
	}
	if _, err := DecodeReport([]byte(bad)); err == nil {
		t.Fatal("report accepted inexact recipe")
	}
}

func TestPreviousRecipe_RejectsInexactNumbers(t *testing.T) {
	base := string(decisionReport(t, nil))
	bad := strings.Replace(base, `"lexical_weight":0.5`, `"lexical_weight":0.50000000000000001`, 1)
	if bad == base {
		t.Fatal("missing weight")
	}
	if _, err := ParseDecisionReport([]byte(bad)); err == nil {
		t.Error("report accepted inexact weight")
	}
	previous, err := ParseDecisionReport([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	metadata := `{"country":"vn","rel":"20990101_1","retrieval_recipe":` + string(previous.RetrievalRecipe) + `}`
	bad = strings.Replace(metadata, `"lexical_weight":0.5`, `"lexical_weight":0.50000000000000001`, 1)
	if bad == metadata {
		t.Fatal("missing metadata weight")
	}
	path := filepath.Join(t.TempDir(), "metadata.json")
	if err = os.WriteFile(path, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	if err = readPreviousRecipe(&previous, path); err == nil {
		t.Fatal("metadata accepted inexact weight")
	}
}
