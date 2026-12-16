package evaluation

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
)

func TestDecodeCurrentReport_RecipeContract(t *testing.T) {
	digest := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name    string
		version int
		payload bool
		digests map[string]string
		accept  bool
	}{
		{"legacy one", 1, false, map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}, true},
		{"legacy with payload", 1, true, map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}, false},
		{"current missing payload", 2, false, map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}, false},
		{"current missing digests", 2, true, map[string]string{"retrieval": digest}, false},
		{"current all digests", 2, true, map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := decisionReport(t, func(r map[string]any) {
				r["version"] = tc.version
				r["recipes"] = tc.digests
				if !tc.payload {
					delete(r, "retrieval_recipe")
				}
			})
			if _, err := DecodeCurrentReport(data); (err == nil) != tc.accept {
				t.Fatalf("accepted=%t err=%v", err == nil, err)
			}
		})
	}
}

func TestDecodeCurrentReport_VersionOneRefusesAnyPayload(t *testing.T) {
	base := decisionReport(t, func(r map[string]any) {
		r["version"] = 1
		digest := strings.Repeat("a", 64)
		r["recipes"] = map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}
	})
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(base, &fields); err != nil {
		t.Fatal(err)
	}
	full := fields["retrieval_recipe"]
	for _, payload := range []json.RawMessage{json.RawMessage(`null`), json.RawMessage(`{}`), full} {
		fields["retrieval_recipe"] = payload
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = DecodeCurrentReport(data); err == nil || !strings.Contains(err.Error(), "version 1 current report must not contain retrieval recipe") {
			t.Errorf("unexpected error: %v", err)
		}
	}
}

func TestCurrentReport_PythonShapeMatrix(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "github"))
	if err != nil {
		t.Fatal(err)
	}
	script := `import sys, unittest
sys.path.insert(0,sys.argv[1])
suite=unittest.defaultTestLoader.loadTestsFromName('corpus_version_test.VersionThreeTest.test_report_recipe_shape_matrix')
result=unittest.TextTestRunner().run(suite)
if not result.wasSuccessful(): sys.exit(1)`
	if output, err := exec.Command("python3", "-I", "-B", "-c", script, root).CombinedOutput(); err != nil {
		t.Fatalf("Python report shape matrix: %v: %s", err, output)
	}
	shapes := []string{"omitted", "full", "without_tail", "missing_dense", "minimal", "empty", "null", "unknown", "without_tail_unknown", "without_tail_missing_dense", "without_tail_missing_ann", "without_tail_recipe1", "without_tail_recipe2", "without_tail_recipe3", "without_tail_recipe4", "without_tail_recipe5", "recipe1", "recipe2", "recipe3", "recipe4", "recipe5"}
	for version := 1; version <= 5; version++ {
		for _, shape := range shapes {
			t.Run(fmt.Sprintf("v%d/%s", version, shape), func(t *testing.T) {
				recipe := retrieval.Recipe3()
				if version == 5 {
					recipe = retrieval.Recipe4()
				}
				raw, err := recipe.JSON()
				if err != nil {
					t.Fatal(err)
				}
				var r map[string]any
				if err = json.Unmarshal(raw, &r); err != nil {
					t.Fatal(err)
				}
				caseName := shape
				if strings.HasPrefix(caseName, "without_tail") {
					delete(r, "non_current_tail")
					caseName = strings.TrimPrefix(caseName, "without_tail_")
				}
				switch caseName {
				case "unknown":
					r["extra"] = 1
				case "missing_dense":
					delete(r, "dense_depth")
				case "missing_ann":
					delete(r["ann"].(map[string]any), "pool_min")
				default:
					if strings.HasPrefix(caseName, "recipe") {
						n := int(caseName[len(caseName)-1] - '0')
						r["version"] = n
						if n >= 3 {
							r["sibling_merge"] = "article-clauses/1"
						} else {
							delete(r, "sibling_merge")
						}
						if n >= 4 {
							r["query_gate"] = "vn-restore/1"
						} else {
							r["query_gate"] = "vn-marks/1"
						}
						if n >= 5 {
							r["routing"] = "vn-number/2"
						} else {
							r["routing"] = "vn-number/1"
						}
					}
				}
				d := strings.Repeat("a", 64)
				fields := map[string]any{"version": version, "retrieval_recipe": r, "recipes": map[string]string{"query": d, "document": d, "chunk": d, "lexical": d, "retrieval": d}}
				switch shape {
				case "omitted":
					delete(fields, "retrieval_recipe")
				case "empty":
					fields["retrieval_recipe"] = map[string]any{}
				case "null":
					fields["retrieval_recipe"] = nil
				case "minimal":
					fields["retrieval_recipe"] = map[string]any{"version": 2, "abstention": map[string]any{"status": "provisional-old-product"}}
				}
				data, err := json.Marshal(fields)
				if err != nil {
					t.Fatal(err)
				}
				_, err = DecodeCurrentReport(data)
				want := version == 1 && shape == "omitted" || version >= 2 && version <= 4 && (shape == "full" || shape == "recipe2" || shape == "recipe3") || version == 5 && (shape == "full" || shape == "recipe4")
				if (err == nil) != want {
					t.Errorf("Go accepted=%t Python accepted=%t error=%v", err == nil, want, err)
				}
			})
		}
	}
}

func TestReportAndCalibration_EnvelopeDepth(t *testing.T) {
	deep := strings.Repeat("[", 70) + "0" + strings.Repeat("]", 70)
	for _, tc := range []struct {
		name   string
		decode func([]byte) error
	}{
		{"report", func(data []byte) error { _, err := DecodeReport(data); return err }},
		{"calibration", func(data []byte) error { _, err := DecodeCalibration(data); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.decode([]byte(`{"outside":` + deep + `}`)); err != nil {
				t.Fatalf("deep envelope refused: %v", err)
			}
			if err := tc.decode([]byte(`{"retrieval_recipe":{"nested":` + deep + `}}`)); err == nil {
				t.Fatal("nested retrieval recipe accepted")
			}
		})
	}
}

func TestPreviousReport_KeepsRetrievalOnlyDigest(t *testing.T) {
	data := decisionReport(t, nil)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseDecisionReport(data); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "github"))
	if err != nil {
		t.Fatal(err)
	}
	script := `import sys
sys.path.insert(0,sys.argv[1])
from corpus_manifest import decode
from corpus_previous import bind_previous_recipe
report=decode(sys.stdin.buffer.read())
bind_previous_recipe(report,{'recipes':{'retrieval':report['retrieval_recipe']}})`
	cmd := exec.Command("python3", "-I", "-B", "-c", script, root)
	cmd.Stdin = strings.NewReader(string(data))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Python refused legacy report: %v: %s", err, output)
	}
}
