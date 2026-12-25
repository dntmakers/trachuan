package evaluation

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReport_RejectsOversizedPresentRecipeInGoAndPython(t *testing.T) {
	control := decisionReport(t, nil)
	if _, err := DecodeReport(control); err != nil {
		t.Fatalf("Go rejected control: %v", err)
	}
	data := decisionReport(t, func(report map[string]any) {
		recipe := report["retrieval_recipe"].(map[string]any)
		recipe["dense_depth"] = json.Number(strings.Repeat("9", 309))
	})
	if _, err := DecodeReport(data); err == nil {
		t.Error("Go accepted oversized present recipe")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "github"))
	if err != nil {
		t.Fatal(err)
	}
	script := `import sys
sys.path.insert(0,sys.argv[1])
from corpus_manifest import decode
from corpus_recipes import supported_retrieval
report=decode(sys.stdin.buffer.read())
try:
 supported_retrieval(report['retrieval_recipe'])
except ValueError:
 pass
else:
 raise AssertionError('Python accepted oversized present recipe')`
	controlScript := `import sys
sys.path.insert(0,sys.argv[1])
from corpus_manifest import decode
from corpus_recipes import supported_retrieval
supported_retrieval(decode(sys.stdin.buffer.read())['retrieval_recipe'])`
	controlCmd := exec.Command("python3", "-I", "-B", "-c", controlScript, root)
	controlCmd.Stdin = strings.NewReader(string(control))
	if output, err := controlCmd.CombinedOutput(); err != nil {
		t.Fatalf("Python rejected control: %v: %s", err, output)
	}
	cmd := exec.Command("python3", "-I", "-B", "-c", script, root)
	cmd.Stdin = strings.NewReader(string(data))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Python verdict differs: %v: %s", err, output)
	}
}

func TestDecodeReport_RejectsOverflowCalibrationInGoAndPython(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "github"))
	if err != nil {
		t.Fatal(err)
	}
	script := `import sys
sys.path.insert(0,sys.argv[1])
from corpus_manifest import decode, validate_report
report=decode(sys.stdin.buffer.read())
try:
 validate_report(report,'vn','20990101_1')
except ValueError as exc:
 if 'non-finite report value' not in str(exc): raise
else:
 raise AssertionError('Python accepted overflow')`
	for _, token := range []string{"1e400", strings.Repeat("9", 309)} {
		t.Run(fmt.Sprintf("%d-bytes", len(token)), func(t *testing.T) {
			calibration := `{"primary_threshold":` + token + `}`
			previous := decisionReport(t, func(report map[string]any) { report["calibration"] = json.RawMessage(calibration) })
			if _, err := DecodeReport(previous); err == nil {
				t.Error("current report accepted overflow")
			}
			if _, err := ParseDecisionReport(previous); err == nil {
				t.Error("previous report accepted overflow")
			}
			if _, err := DecodeCalibration([]byte(calibration)); err == nil {
				t.Error("calibration accepted overflow")
			}
			cmd := exec.Command("python3", "-I", "-B", "-c", script, root)
			cmd.Stdin = strings.NewReader(string(previous))
			if output, runErr := cmd.CombinedOutput(); runErr != nil {
				t.Fatalf("Python verdict differs: %v: %s", runErr, output)
			}
		})
	}
	if _, err := DecodeCalibration([]byte(`{"nested":[1e400]}`)); err == nil {
		t.Fatal("nested overflow accepted")
	}
}

func TestPreviousCalibration_MRRNumbersRetainMainSemantics(t *testing.T) {
	data := decisionReport(t, func(report map[string]any) {
		report["calibration"] = json.RawMessage(`{"name":"mrr","gating":true,"previous":0.5,"high_water":0.5,"tolerance":0.005,"within_tolerance":true,"losses":[],"revision":{"cases":1,"value":0.5,"revised":[]},"primary_threshold":0.50000000000000001}`)
	})
	if _, err := ParseDecisionReport(data); err != nil {
		t.Fatalf("valid previous calibration rejected: %v", err)
	}
}

func TestPreviousCalibration_ResearchOverrides(t *testing.T) {
	for _, field := range []string{`"merge_siblings":true`, `"historical_policy":"legacy"`} {
		data := decisionReport(t, func(report map[string]any) {
			report["calibration"] = json.RawMessage(`{"primary_threshold":0.50000000000000001,` + field + `}`)
		})
		if _, err := ParseDecisionReport(data); err == nil {
			t.Errorf("accepted removed override %s", field)
		}
	}
	for _, field := range []string{`"cap_override":4`, `"article_cap_override":3`, `"non_current_tail":1`, `"not_yet_eligible":true`} {
		data := decisionReport(t, func(report map[string]any) {
			report["calibration"] = json.RawMessage(`{"primary_threshold":0.50000000000000001,` + field + `}`)
		})
		report, err := ParseDecisionReport(data)
		if err != nil || !report.carriesOverride {
			t.Errorf("override %s not retained: %v", field, err)
		}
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

func TestDecodeReport_RejectsNullRetrievalRecipe(t *testing.T) {
	if _, err := DecodeReport([]byte(`{"retrieval_recipe":null}`)); err == nil {
		t.Fatal("accepted null retrieval recipe")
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

func TestDecodeReport_IntegerFieldErrorKeepsToken(t *testing.T) {
	base := string(decisionReport(t, nil))
	bad := strings.Replace(base, `"dense_depth":50`, `"dense_depth":50.0`, 1)
	if bad == base {
		t.Fatal("missing integer field")
	}
	_, err := DecodeReport([]byte(bad))
	if err == nil || !strings.Contains(err.Error(), "cannot unmarshal number 50.0") {
		t.Fatalf("unexpected error: %v", err)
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
