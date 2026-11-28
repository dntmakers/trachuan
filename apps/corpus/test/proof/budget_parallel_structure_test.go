//go:build integration && faultinject

package proof

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/testwait"
)

func TestProofs_ParallelOnlyInBudgetHelper(t *testing.T) {
	cmd := exec.CommandContext(testwait.Context(t, t.Context()), "go", "list", "-deps", "-test", "-export", "-json", "-tags=integration,faultinject", ".")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("list proof dependencies: %v", err)
	}
	type listedPackage struct {
		ImportPath  string
		Export      string
		GoFiles     []string
		CgoFiles    []string
		TestGoFiles []string
	}
	decoder := json.NewDecoder(bytes.NewReader(out))
	exports := make(map[string]string)
	var files []string
	for {
		var p listedPackage
		if err := decoder.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if p.Export != "" {
			exports[p.ImportPath] = p.Export
		}
		if p.ImportPath == "danny.vn/trachuan/apps/corpus/test/proof" {
			files = append(files, p.GoFiles...)
			files = append(files, p.CgoFiles...)
			files = append(files, p.TestGoFiles...)
		}
	}
	if len(files) == 0 {
		t.Fatal("no proof test files")
	}
	fset := token.NewFileSet()
	parsed := make([]*ast.File, 0, len(files))
	for _, name := range files {
		file, err := parser.ParseFile(fset, filepath.Clean(name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, file)
	}
	info := &types.Info{Selections: make(map[*ast.SelectorExpr]*types.Selection)}
	lookup := func(path string) (io.ReadCloser, error) { return os.Open(exports[path]) }
	cfg := types.Config{Importer: importer.ForCompiler(fset, "gc", lookup)}
	if _, err := cfg.Check("danny.vn/trachuan/apps/corpus/test/proof", fset, parsed, info); err != nil {
		t.Fatalf("type-check proof tests: %v", err)
	}
	for i, file := range parsed {
		ast.Inspect(file, func(node ast.Node) bool {
			if fn, ok := node.(*ast.FuncDecl); ok && files[i] == "budget_test.go" && fn.Name.Name == "proofBudget" {
				return false
			}
			sel, ok := node.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Parallel" {
				return true
			}
			selection := info.Selections[sel]
			if selection == nil {
				return true
			}
			method, ok := selection.Obj().(*types.Func)
			if !ok || method.Pkg() == nil || method.Pkg().Path() != "testing" {
				return true
			}
			signature, ok := method.Type().(*types.Signature)
			if ok && signature.Recv() != nil && signature.Recv().Type().String() == "*testing.T" {
				t.Errorf("%s: testing.T.Parallel is only allowed in proofBudget", fset.Position(sel.Pos()))
			}
			return true
		})
	}
}
