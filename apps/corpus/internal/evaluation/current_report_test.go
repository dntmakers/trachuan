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

func TestCurrentReport_ExactKeysAndDevelopmentRecipe(t *testing.T) {
	digest := strings.Repeat("a", 64)
	data := decisionReport(t, func(r map[string]any) {
		r["version"] = 1
		r["Version"] = r["version"]
		delete(r, "version")
		r["recipes"] = map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}
	})
	if _, err := DecodeCurrentReport(data); err == nil {
		t.Error("accepted case-aliased version with a legacy payload")
	}
	for _, key := range []string{"Retrieval_recipe", "Country", "verſion", "bad-key", "9field"} {
		bad := decisionReport(t, func(r map[string]any) {
			r["recipes"] = map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}
			r[key] = 1
		})
		if _, err := DecodeCurrentReport(bad); err == nil {
			t.Errorf("accepted invalid field %q", key)
		}
	}
	recipe, err := retrieval.Recipe5().JSON()
	if err != nil {
		t.Fatal(err)
	}
	data = decisionReport(t, func(r map[string]any) {
		r["version"] = 4
		r["retrieval_recipe"] = json.RawMessage(recipe)
		r["recipes"] = map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}
	})
	if _, err := DecodeCurrentReport(data); err != nil {
		t.Errorf("refused development recipe 5: %v", err)
	}
}

func TestCurrentReport_PythonKeyAliases(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "github"))
	if err != nil {
		t.Fatal(err)
	}
	script := `import sys
sys.path.insert(0,sys.argv[1])
from corpus_manifest_schema import decode_report
try: decode_report(sys.stdin.buffer.read())
except ValueError: sys.exit(1)`
	digest := strings.Repeat("a", 64)
	for _, version := range []int{1, 2} {
		control := decisionReport(t, func(r map[string]any) {
			r["version"] = version
			r["recipes"] = map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}
			if version == 1 {
				delete(r, "retrieval_recipe")
			}
		})
		if _, err := DecodeCurrentReport(control); err != nil {
			t.Fatalf("Go control v%d: %v", version, err)
		}
		cmd := exec.Command("python3", "-I", "-B", "-c", script, root)
		cmd.Stdin = strings.NewReader(string(control))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Python control v%d: %v %s", version, err, output)
		}
		for _, alias := range []string{"Version", "verſion", "Retrieval_recipe", "Country"} {
			for _, replace := range []bool{false, true} {
				t.Run(fmt.Sprintf("v%d/%s/replace=%t", version, alias, replace), func(t *testing.T) {
					data := decisionReport(t, func(r map[string]any) {
						r["version"] = version
						r["recipes"] = map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}
						if version == 1 && (alias != "Retrieval_recipe" || replace) {
							delete(r, "retrieval_recipe")
						}
						key := map[string]string{"Version": "version", "verſion": "version", "Retrieval_recipe": "retrieval_recipe", "Country": "country"}[alias]
						value, ok := r[key]
						if !ok {
							value = map[string]any{}
						}
						if replace {
							delete(r, key)
						}
						r[alias] = value
					})
					if _, err := DecodeCurrentReport(data); err == nil {
						t.Error("Go accepted alias")
					}
					cmd := exec.Command("python3", "-I", "-B", "-c", script, root)
					cmd.Stdin = strings.NewReader(string(data))
					if output, err := cmd.CombinedOutput(); err == nil || len(output) != 0 {
						t.Errorf("unexpected Python result: %v %s", err, output)
					}
				})
			}
		}
	}
}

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
suite=unittest.TestSuite(unittest.defaultTestLoader.loadTestsFromName('corpus_version_test.VersionThreeTest.'+name) for name in ('test_report_recipe_shape_matrix','test_report_versions_branch_matrix'))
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
				scorer := "agent-eval/6"
				if version == 1 {
					scorer = "agent-eval/4"
				}
				if version == 2 {
					scorer = "agent-eval/5"
				}
				fields := map[string]any{"version": version, "scorer": scorer, "retrieval_recipe": r, "recipes": map[string]string{"query": d, "document": d, "chunk": d, "lexical": d, "retrieval": d}}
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
				report, err := DecodeCurrentReport(data)
				if err == nil {
					err = ValidateReportSigningPolicy(report)
				}
				want := version == 1 && shape == "omitted" || version >= 2 && version <= 4 && (shape == "full" || shape == "recipe2" || shape == "recipe3") || version == 5 && (shape == "full" || shape == "recipe4")
				if (err == nil) != want {
					t.Errorf("Go accepted=%t Python accepted=%t error=%v", err == nil, want, err)
				}
			})
		}
	}
}

func TestSigningPolicy_PythonVersions(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "github"))
	if err != nil {
		t.Fatal(err)
	}
	script := `import json,sys
sys.path.insert(0,sys.argv[1])
from corpus_comparison import versions
try: versions(json.load(sys.stdin))
except ValueError: sys.exit(1)`
	type policyCase struct {
		name           string
		version        int
		scorer, recipe string
		accept         bool
	}
	var cases []policyCase
	for _, version := range []int{0, 6} {
		cases = append(cases, policyCase{fmt.Sprintf("outside-%d", version), version, "invalid", `null`, false})
	}
	for version, scorers := range map[int][]string{1: {"agent-eval/1", "agent-eval/2", "agent-eval/3", "agent-eval/4"}, 2: {"agent-eval/5"}, 3: {"agent-eval/6"}, 4: {"agent-eval/6"}, 5: {"agent-eval/6"}} {
		recipeVersion := 3
		if version == 5 {
			recipeVersion = 4
		}
		validRecipe := fmt.Sprintf(`{"version":%d,"query_gate":"vn-restore/1","abstention":{"status":"provisional-old-product"}}`, recipeVersion)
		for _, scorer := range scorers {
			cases = append(cases, policyCase{fmt.Sprintf("v%d-%s", version, scorer), version, scorer, validRecipe, true})
		}
		scorer := scorers[0]
		cases = append(cases, policyCase{fmt.Sprintf("v%d-wrong-scorer", version), version, "unsupported", validRecipe, false})
		if version == 1 {
			continue
		}
		for name, recipe := range map[string]string{"recipe-missing": "", "recipe-not-object": "[]", "abstention-missing": `{"version":3}`, "abstention-not-object": `{"version":3,"abstention":[]}`} {
			cases = append(cases, policyCase{fmt.Sprintf("v%d-%s", version, name), version, scorer, recipe, false})
		}
		for _, status := range []string{"unsupported", "provisional-old-product", "old-product+development"} {
			recipe := fmt.Sprintf(`{"version":%d,"query_gate":"vn-restore/1","abstention":{"status":%q}}`, recipeVersion, status)
			cases = append(cases, policyCase{fmt.Sprintf("v%d-status-%s", version, status), version, scorer, recipe, status != "unsupported"})
		}
		for n := 1; n <= 5; n++ {
			recipe := fmt.Sprintf(`{"version":%d,"query_gate":"vn-restore/1","abstention":{"status":"provisional-old-product"}}`, n)
			accept := version < 5 && (n == 2 || n == 3) || version == 5 && n == 4
			cases = append(cases, policyCase{fmt.Sprintf("v%d-recipe-version-%d", version, n), version, scorer, recipe, accept})
		}
	}
	cases = append(cases, policyCase{"v5-recipe4-gate-invalid", 5, "agent-eval/6", `{"version":4,"query_gate":"vn-marks/1","abstention":{"status":"provisional-old-product"}}`, false})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report := Report{Version: tc.version, Scorer: tc.scorer, RetrievalRecipe: json.RawMessage(tc.recipe)}
			err := ValidateReportSigningPolicy(report)
			if (err == nil) != tc.accept {
				t.Errorf("Go error: %v", err)
			}
			fields := map[string]any{"version": tc.version, "scorer": tc.scorer}
			if tc.recipe != "" {
				fields["retrieval_recipe"] = json.RawMessage(tc.recipe)
			}
			data, marshalErr := json.Marshal(fields)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			cmd := exec.Command("python3", "-I", "-B", "-c", script, root)
			cmd.Stdin = strings.NewReader(string(data))
			if output, runErr := cmd.CombinedOutput(); (runErr == nil) != tc.accept || len(output) != 0 {
				t.Errorf("Python error: %v %s", runErr, output)
			}
		})
	}
}

func TestCurrentReport_PythonVersionTypes(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deploy", "github"))
	if err != nil {
		t.Fatal(err)
	}
	script := `import json,sys
sys.path.insert(0,sys.argv[1])
from corpus_comparison import versions
try: versions(json.load(sys.stdin))
except ValueError: sys.exit(1)`
	type typeCase struct {
		name    string
		version int
		mutate  func(map[string]any)
		accept  bool
	}
	var cases []typeCase
	for name, value := range map[string]any{"float": json.Number("2.0"), "bool": true, "string": "2", "null": nil} {
		cases = append(cases, typeCase{"version-" + name, 2, func(r map[string]any) { r["version"] = value }, false})
	}
	cases = append(cases, typeCase{"version-missing", 2, func(r map[string]any) { delete(r, "version") }, false})
	for version := 1; version <= 5; version++ {
		cases = append(cases, typeCase{fmt.Sprintf("v%d-control", version), version, func(map[string]any) {}, true})
		cases = append(cases, typeCase{fmt.Sprintf("v%d-scorer-missing", version), version, func(r map[string]any) { delete(r, "scorer") }, false})
		cases = append(cases, typeCase{fmt.Sprintf("v%d-scorer-null", version), version, func(r map[string]any) { r["scorer"] = nil }, false})
		if version == 1 {
			continue
		}
		cases = append(cases, typeCase{fmt.Sprintf("v%d-status-missing", version), version, func(r map[string]any) {
			delete(r["retrieval_recipe"].(map[string]any)["abstention"].(map[string]any), "status")
		}, false})
		cases = append(cases, typeCase{fmt.Sprintf("v%d-status-null", version), version, func(r map[string]any) {
			r["retrieval_recipe"].(map[string]any)["abstention"].(map[string]any)["status"] = nil
		}, false})
		for name, value := range map[string]any{"float": json.Number("2.0"), "bool": true, "string": "2", "null": nil} {
			cases = append(cases, typeCase{fmt.Sprintf("v%d-recipe-version-%s", version, name), version, func(r map[string]any) { r["retrieval_recipe"].(map[string]any)["version"] = value }, false})
		}
		cases = append(cases, typeCase{fmt.Sprintf("v%d-recipe-version-missing", version), version, func(r map[string]any) { delete(r["retrieval_recipe"].(map[string]any), "version") }, false})
	}
	digest := strings.Repeat("a", 64)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := decisionReport(t, func(r map[string]any) {
				r["version"] = tc.version
				r["recipes"] = map[string]string{"query": digest, "document": digest, "chunk": digest, "lexical": digest, "retrieval": digest}
				if tc.version == 1 {
					r["scorer"] = "agent-eval/4"
					delete(r, "retrieval_recipe")
				} else if tc.version >= 3 {
					r["scorer"] = "agent-eval/6"
				}
				if tc.version == 5 {
					raw, recipeErr := retrieval.Recipe4().JSON()
					if recipeErr != nil {
						t.Fatal(recipeErr)
					}
					var recipe map[string]any
					if recipeErr = json.Unmarshal(raw, &recipe); recipeErr != nil {
						t.Fatal(recipeErr)
					}
					r["retrieval_recipe"] = recipe
				}
				tc.mutate(r)
			})
			report, decodeErr := DecodeCurrentReport(data)
			if decodeErr == nil {
				decodeErr = ValidateReportSigningPolicy(report)
			}
			if (decodeErr == nil) != tc.accept {
				t.Errorf("Go accepted=%t error=%v", decodeErr == nil, decodeErr)
			}
			cmd := exec.Command("python3", "-I", "-B", "-c", script, root)
			cmd.Stdin = strings.NewReader(string(data))
			if output, runErr := cmd.CombinedOutput(); (runErr == nil) != tc.accept || len(output) != 0 {
				t.Errorf("Python error=%v output=%s", runErr, output)
			}
		})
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
