package retrieval

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

func TestLawReleaseRecipeDecoderGuard(t *testing.T) {
	root := filepath.Join("..", "..")
	for path, name := range map[string]string{
		"internal/retrieval/release.go":                          "ReadRelease",
		"apps/corpus/internal/stage/build/release_recipe_row.go": "readReleaseRecipes",
		"apps/corpus/internal/cli/release_row.go":                "releaseRecipeHashInputs",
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
					found = found || f.Name == "DecodeLawRecipeSet"
				case *ast.SelectorExpr:
					found = found || f.Sel.Name == "DecodeLawRecipeSet"
				}
				return true
			})
		}
		if !found {
			t.Errorf("%s:%s must call DecodeLawRecipeSet", path, name)
		}
	}
}
