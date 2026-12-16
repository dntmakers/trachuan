package evaluation

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

func TestLawCalibrationReaderGuard(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	for path, name := range map[string]string{
		"apps/corpus/internal/evaluation/strict_json.go": "DecodeReport",
		"apps/corpus/internal/evaluation/calibrate.go":   "ValidateCalibration",
		"apps/corpus/internal/stage/build/record.go":     "verifyCalibration",
	} {
		tree, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, path), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, decl := range tree.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != name || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch f := call.Fun.(type) {
				case *ast.Ident:
					found = found || f.Name == "DecodeCalibration"
				case *ast.SelectorExpr:
					found = found || f.Sel.Name == "DecodeCalibration"
				}
				return true
			})
		}
		if !found {
			t.Errorf("%s:%s must call DecodeCalibration", path, name)
		}
	}
}

func TestLawReportReaderGuard(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	for path, name := range map[string]string{
		"apps/corpus/internal/evaluation/previous_report.go":         "decodePreviousReport",
		"apps/corpus/internal/run/status.go":                         "qualityFields",
		"apps/corpus/internal/stage/eval/resolve_reader.go":          "ResolveWithInputs",
		"apps/corpus/internal/stage/evidence/inputs.go":              "resolveInputs",
		"apps/corpus/internal/stage/evidence/schema3_authorities.go": "prepareSchema3Authorities",
		"apps/corpus/internal/cli/release_row_decision.go":           "applyReleaseDecision",
	} {
		tree, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, path), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		expected := "DecodeCurrentReport"
		if name == "decodePreviousReport" {
			expected = "DecodeReport"
		}
		found := false
		for _, decl := range tree.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != name || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch f := call.Fun.(type) {
				case *ast.Ident:
					found = found || f.Name == expected
					if expected == "DecodeCurrentReport" && f.Name == "DecodeReport" {
						t.Errorf("%s:%s uses bare report decoder", path, name)
					}
				case *ast.SelectorExpr:
					found = found || f.Sel.Name == expected
					if expected == "DecodeCurrentReport" && f.Sel.Name == "DecodeReport" {
						t.Errorf("%s:%s uses bare report decoder", path, name)
					}
				}
				return true
			})
		}
		if !found {
			t.Errorf("%s:%s must call %s", path, name, expected)
		}
	}
}
