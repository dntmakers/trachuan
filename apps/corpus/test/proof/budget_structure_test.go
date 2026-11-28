//go:build integration && faultinject

package proof

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProofs_UseBudgetHelper(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Clean(entry.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !strings.HasPrefix(fn.Name.Name, "TestProof_") {
				continue
			}
			if len(fn.Body.List) == 0 {
				t.Errorf("%s has no budget", fn.Name.Name)
				continue
			}
			first, ok := fn.Body.List[0].(*ast.ExprStmt)
			if !ok {
				t.Errorf("%s must start with proofBudget", fn.Name.Name)
			} else if call, ok := first.X.(*ast.CallExpr); !ok {
				t.Errorf("%s must start with proofBudget", fn.Name.Name)
			} else if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "proofBudget" {
				t.Errorf("%s must start with proofBudget", fn.Name.Name)
			}
			budgets := 0
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "proofBudget" {
					budgets++
				}
				if selector, ok := call.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "Parallel" {
					if receiver, ok := selector.X.(*ast.Ident); ok && receiver.Name == "t" {
						t.Errorf("%s calls t.Parallel directly", fn.Name.Name)
					}
				}
				return true
			})
			if budgets != 1 {
				t.Errorf("%s calls proofBudget %d times", fn.Name.Name, budgets)
			}
		}
	}
}
