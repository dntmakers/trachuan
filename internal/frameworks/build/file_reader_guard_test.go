package build

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestBuildArtifactFileAccessGuard(t *testing.T) {
	allowed := map[string]string{
		"artifacts.go:outputHashes:manifest.json":                     "excludes the step manifest from output hashes",
		"artifacts.go:validate:manifest.json":                         "validates a staged step manifest",
		"artifacts.go:seal:manifest.json":                             "writes and hashes the step manifest",
		"calibration_artifact.go:persistCalibration:calibration.json": "writes calibration",
		"snapshot_law.go:lawInputLimit:manifest.json":                 "limits a separate signed law manifest",
		"database.go:buildStep:build.json":                            "writes the build record",
		"database.go:validatedBuildManifest:build.json":               "reads build record for decodeBuildManifest",
		"database.go:validatedBuildManifest:calibration.json":         "reads calibration for readCalibration",
		"snapshot_read.go:readSnapshotParseInputs:manifest.json":      "reads the snapshot step manifest",
		"snapshot_read.go:validateFrozenSnapshot:manifest.json":       "checks snapshot artifact names",
		"snapshot_predecessor.go:readPredecessorPair:manifest.json":   "reads a separate signed predecessor manifest",
		"step_read.go:capture:manifest.json":                          "reads step manifests for decodeStepManifest",
		"step_read.go:retainedStepArtifact:build.json":                "checks retained build output names",
		"step_read.go:retainedStepArtifact:calibration.json":          "checks retained calibration output names",
		"step_read.go:validateStep:manifest.json":                     "checks step artifact names",
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		for _, decl := range tree.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			label := "declaration"
			if ok {
				label = fn.Name.Name
			}
			ast.Inspect(decl, func(node ast.Node) bool {
				lit, ok := node.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				value, err := strconv.Unquote(lit.Value)
				if err != nil || value != "build.json" && value != "manifest.json" && value != "calibration.json" {
					return true
				}
				key := name + ":" + label + ":" + value
				if allowed[key] == "" {
					t.Errorf("unguarded artifact filename: %s", key)
				} else {
					seen[key] = true
				}
				return true
			})
		}
	}
	for key := range allowed {
		if !seen[key] {
			t.Errorf("stale artifact filename exception: %s", key)
		}
	}
}
