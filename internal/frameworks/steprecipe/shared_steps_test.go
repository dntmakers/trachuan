package steprecipe_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/frameworks/testfixture"
)

type stepCase struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	Path    string `json:"path"`
	Scope   string `json:"scope"`
	Recipe  string `json:"recipe"`
	Valid   bool   `json:"valid"`
}

func TestSharedStepMutationCoverage(t *testing.T) {
	path := filepath.Join("..", "..", "..", "deploy", "github", "testdata", "frameworks-recipe-vectors.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []stepCase `json:"step_cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]stepCase, len(file.Cases))
	for _, tc := range file.Cases {
		if _, exists := byName[tc.Name]; exists {
			t.Fatal("duplicate step case " + tc.Name)
		}
		byName[tc.Name] = tc
	}
	for _, tc := range file.Cases {
		if !tc.Valid || tc.Path != "" {
			continue
		}
		var root any
		dec := json.NewDecoder(strings.NewReader(tc.Recipe))
		dec.UseNumber()
		if err := dec.Decode(&root); err != nil {
			t.Fatal(err)
		}
		prefix := strings.TrimSuffix(tc.Name, "/valid")
		for _, field := range leafPaths(root, "") {
			mutation, ok := byName[prefix+"/"+field]
			if !ok || mutation.Recipe == tc.Recipe {
				t.Errorf("missing mutation for %s/%s", prefix, field)
			}
		}
	}
}

func stepVerdict(name string, raw []byte) bool {
	switch name {
	case "dense":
		_, err := steprecipe.DecodeDense(raw)
		return err == nil
	case "lexical":
		_, err := steprecipe.DecodeLexical(raw)
		return err == nil
	case "retrieval":
		_, err := steprecipe.DecodeRetrieval(raw)
		return err == nil
	default:
		_, err := steprecipe.DecodeStep(name, raw, parse.Default())
		return err == nil
	}
}

func leafPaths(value any, prefix string) []string {
	var paths []string
	if prefix != "" {
		paths = append(paths, prefix)
	}
	switch node := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(node))
		for key := range node {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			path := key
			if prefix != "" {
				path = prefix + "." + key
			}
			paths = append(paths, leafPaths(node[key], path)...)
		}
	case []any:
		for i, item := range node {
			paths = append(paths, leafPaths(item, fmt.Sprintf("%s[%d]", prefix, i))...)
		}
	}
	return paths
}

func mutateLeaf(value any, target, prefix string, wrongType bool) any {
	if target == prefix {
		if wrongType {
			return nil
		}
		switch item := value.(type) {
		case bool:
			return !item
		case json.Number:
			return json.Number("999")
		case string:
			return item + "-changed"
		default:
			return "changed"
		}
	}
	switch node := value.(type) {
	case map[string]any:
		for key, item := range node {
			path := key
			if prefix != "" {
				path = prefix + "." + key
			}
			node[key] = mutateLeaf(item, target, path, wrongType)
		}
	case []any:
		for i, item := range node {
			node[i] = mutateLeaf(item, target, fmt.Sprintf("%s[%d]", prefix, i), wrongType)
		}
	}
	return value
}

type stepFixture struct {
	name string
	raw  json.RawMessage
}

func stepFixtures(t *testing.T, name string, version int) []stepFixture {
	t.Helper()
	fixtures := []stepFixture{{"", testfixture.RecipeFixture(t, name, version)[name]}}
	if name != "parse" {
		return fixtures
	}
	for _, id := range []string{"pci-dss-4-0-1-pdf", "iso27001-2022-amd1-pdf", "tcvn14423-2025-ocr", "cobit-2019-pdf"} {
		entry, ok := parse.Default().Requirements(id)
		if !ok {
			t.Fatal("missing parser fixture " + id)
		}
		identity := ""
		if entry.Layout || entry.BBox {
			identity = strings.Repeat("a", 64)
		}
		params := steprecipe.NewParseParameters([]steprecipe.Binding{steprecipe.BindingFor(id, entry)}, identity).Map()
		if version > 5 {
			params["ocr_gate"], params["ocr_waivers"] = version-5, 1
			bindings := params["parsers"].([]map[string]any)
			bindings[0]["ocr_pages"] = entry.OCRPages
		}
		raw, err := json.Marshal(steprecipe.Step{Name: "parse", Version: version, Parameters: params})
		if err != nil {
			t.Fatal(err)
		}
		fixtures = append(fixtures, stepFixture{id, raw})
		if id == "pci-dss-4-0-1-pdf" {
			params["pdf_extractor_version"] = "26.11.0"
			legacy, err := json.Marshal(steprecipe.Step{Name: "parse", Version: version, Parameters: params})
			if err != nil {
				t.Fatal(err)
			}
			fixtures = append(fixtures, stepFixture{id + "-legacy-runtime", legacy})
		}
	}
	return fixtures
}

func versionsUnknownToPython(name string) []int {
	if name == "parse" {
		return []int{8}
	}
	return nil
}

func TestParseEight_RefusesEveryChangedLeaf(t *testing.T) {
	for _, fixture := range stepFixtures(t, "parse", 7) {
		raw := strings.NewReplacer(`"version":7`, `"version":8`, `"schema":"controls/1"`, `"schema":"controls/2"`).Replace(string(fixture.raw))
		if !stepVerdict("parse", []byte(raw)) {
			t.Fatal("Go rejected valid parse/8 " + fixture.name)
		}
		decode := func(text string) any {
			var root any
			dec := json.NewDecoder(strings.NewReader(text))
			dec.UseNumber()
			if err := dec.Decode(&root); err != nil {
				t.Fatal(err)
			}
			return root
		}
		for _, path := range leafPaths(decode(raw), "") {
			for _, wrongType := range []bool{false, true} {
				mutated, err := json.Marshal(mutateLeaf(decode(raw), path, "", wrongType))
				if err != nil {
					t.Fatal(err)
				}
				if stepVerdict("parse", mutated) {
					t.Errorf("parse/8 %s accepted a changed %s", fixture.name, path)
				}
			}
		}
	}
}

func stepCases(t *testing.T) []stepCase {
	t.Helper()
	var cases []stepCase
	for _, spec := range []struct {
		name     string
		versions []int
	}{
		{"snapshot", []int{2, 3, 4}}, {"parse", []int{5, 6, 7}}, {"relate", []int{4, 5, 6}},
		{"chunk", []int{1}}, {"embed", []int{1}}, {"dense", []int{1}}, {"lexical", []int{1}},
		{"retrieval", []int{2, 4}},
	} {
		if spec.name == "snapshot" || spec.name == "parse" || spec.name == "relate" || spec.name == "chunk" || spec.name == "embed" {
			if !slices.Equal(append(slices.Clone(spec.versions), versionsUnknownToPython(spec.name)...), steprecipe.StepVersions(spec.name)) {
				t.Fatal("step versions changed for " + spec.name)
			}
		} else if spec.name == "retrieval" && !slices.Equal(spec.versions, steprecipe.SupportedRetrievalVersions()) {
			t.Fatal("retrieval versions changed")
		}
		for _, version := range spec.versions {
			for _, fixture := range stepFixtures(t, spec.name, version) {
				raw := fixture.raw
				var root any
				dec := json.NewDecoder(bytes.NewReader(raw))
				dec.UseNumber()
				if err := dec.Decode(&root); err != nil {
					t.Fatal(err)
				}
				name := fmt.Sprintf("%s/%d", spec.name, version)
				if fixture.name != "" {
					name += "/" + fixture.name
				}
				if !stepVerdict(spec.name, raw) {
					t.Fatal("Go rejected valid " + name)
				}
				cases = append(cases, stepCase{name + "/valid", spec.name, version, "", "shared", string(raw), true})
				for _, path := range leafPaths(root, "") {
					dec := json.NewDecoder(bytes.NewReader(raw))
					dec.UseNumber()
					var copy any
					if err := dec.Decode(&copy); err != nil {
						t.Fatal(err)
					}
					mutated, err := json.Marshal(mutateLeaf(copy, path, "", false))
					if err != nil {
						t.Fatal(err)
					}
					scope := "shared"
					if spec.name == "parse" && strings.HasPrefix(path, "parameters.parsers[") {
						scope = "go-only"
					}
					cases = append(cases, stepCase{name + "/" + path, spec.name, version, path, scope, string(mutated), stepVerdict(spec.name, mutated)})
					if scope == "go-only" {
						dec := json.NewDecoder(bytes.NewReader(raw))
						dec.UseNumber()
						var shaped any
						if err := dec.Decode(&shaped); err != nil {
							t.Fatal(err)
						}
						wrong, err := json.Marshal(mutateLeaf(shaped, path, "", true))
						if err != nil {
							t.Fatal(err)
						}
						cases = append(cases, stepCase{name + "/" + path + "/type", spec.name, version, path, "shared", string(wrong), stepVerdict(spec.name, wrong)})
					}
				}
			}
		}
	}
	return cases
}
