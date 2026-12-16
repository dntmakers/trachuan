package build

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildRecipeReaderGuard(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	calls := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(token.NewFileSet(), filepath.Clean(name), nil, 0)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		for _, decl := range tree.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			typed, decoding := false, false
			ast.Inspect(fn, func(node ast.Node) bool {
				if id, ok := node.(*ast.Ident); ok && (id.Name == "buildManifest" || id.Name == "buildRecipeWire") {
					typed = true
				}
				if call, ok := node.(*ast.CallExpr); ok {
					switch f := call.Fun.(type) {
					case *ast.Ident:
						if f.Name == "decodeBuildRecipe" {
							calls[name+":"+fn.Name.Name] = true
						}
					case *ast.SelectorExpr:
						if f.Sel.Name == "Unmarshal" || f.Sel.Name == "Decode" {
							decoding = true
						}
					case *ast.IndexExpr:
						if id, ok := f.Index.(*ast.Ident); ok && (id.Name == "buildManifest" || id.Name == "buildRecipeWire") {
							decoding = true
						}
					}
				}
				return true
			})
			allowed := name == "build_downstream.go" && fn.Name.Name == "decodeBuildManifest" || name == "build_recipe_decode.go" && fn.Name.Name == "decodeBuildRecipe" || name == "calibration_reader.go" && fn.Name.Name == "readCalibration"
			if typed && decoding && !allowed {
				t.Errorf("%s:%s decodes build record outside its reader", name, fn.Name.Name)
			}
		}
	}
	for _, required := range []string{"build_reader.go:storedBuildRecipe", "retrieval_recipe.go:validBuildVersions"} {
		if !calls[required] {
			t.Errorf("missing typed recipe reader call in %s", required)
		}
		delete(calls, required)
	}
	for extra := range calls {
		t.Errorf("unexpected typed recipe reader call in %s", extra)
	}
}
