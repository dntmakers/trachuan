//go:build frameworksproof

package proof

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGrowthBuild_UsesExplicitConfigurationAndNoDumpPath(t *testing.T) {
	files, err := filepath.Glob("growth_*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	forbiddenCalls := map[string]bool{"os.Chdir": true, "os.Setenv": true, "os.Unsetenv": true, "os.Getwd": true, "build.RunWithOptions": true}
	forbiddenNames := map[string]bool{"DumpPath": true, "DatabaseRequest": true}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(fset, name, nil, 0)
		require.NoError(t, parseErr)
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.SelectorExpr:
				if pkg, ok := node.X.(*ast.Ident); ok && forbiddenCalls[pkg.Name+"."+node.Sel.Name] {
					t.Errorf("%s uses %s.%s", fset.Position(node.Pos()), pkg.Name, node.Sel.Name)
				}
				if forbiddenNames[node.Sel.Name] {
					t.Errorf("%s uses %s", fset.Position(node.Pos()), node.Sel.Name)
				}
			case *ast.Ident:
				if forbiddenNames[node.Name] {
					t.Errorf("%s uses %s", fset.Position(node.Pos()), node.Name)
				}
			}
			return true
		})
	}
}

func TestGrowthCorpus_ComparesThroughThePoolRules(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "growth_corpus.go", nil, 0)
	require.NoError(t, err)
	called := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			called[fn.Name] = true
		case *ast.SelectorExpr:
			called[fn.Sel.Name] = true
		}
		return true
	})
	require.True(t, called["ReadPoolSnapshot"])
	require.True(t, called["ComparePools"])
	require.False(t, called["Query"])
	require.False(t, called["DeepEqual"])
}
