//go:build frameworksproof

package proofdb

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProofNames_CannotBeRenamedByRepository(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	require.NoError(t, err)
	findRename := regexp.MustCompile(`(?i)\brename\s+to\b`)
	const databaseFile = "apps/corpus/internal/stage/build/database.go"
	var sites, patterns []string
	files := 0
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules" || entry.Name() == "work") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		files++
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if parseErr != nil {
			return parseErr
		}
		if filepath.ToSlash(rel) == databaseFile {
			patterns = renamePatterns(t, parsed)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			lit, ok := node.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, unquoteErr := strconv.Unquote(lit.Value)
			require.NoError(t, unquoteErr)
			if !findRename.MatchString(value) {
				return true
			}
			function := ""
			for _, decl := range parsed.Decls {
				if fn, isFunc := decl.(*ast.FuncDecl); isFunc && fn.Recv == nil && fn.Pos() <= lit.Pos() && lit.End() <= fn.End() {
					function = fn.Name.Name
				}
			}
			sites = append(sites, filepath.ToSlash(rel)+":"+function)
			return true
		})
		return nil
	})
	require.NoError(t, err)
	require.Greater(t, files, 100)
	require.Equal(t, []string{databaseFile + ":renameToFinal"}, sites)
	expected := []string{`^corpus_tmp_[a-z]{2}_[0-9a-f]{24}$`, `^corpus_[a-z]{2}_[0-9]{8}(_[0-9]{1,2})?$`}
	require.Equal(t, expected, patterns)
	data, err := os.ReadFile(filepath.Join(root, databaseFile))
	require.NoError(t, err)
	for _, pattern := range expected {
		require.Contains(t, string(data), "regexp.MustCompile(`"+pattern+"`)")
		for _, name := range []string{"frameworks_proof_0123456789abcdef0123456789abcdef_0", "frameworks_proof_ffffffffffffffffffffffffffffffff_4294967295"} {
			require.False(t, regexp.MustCompile(pattern).MatchString(name))
		}
	}
}

func renamePatterns(t *testing.T, file *ast.File) []string {
	t.Helper()
	var patterns []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "renameToFinal" {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, isCall := node.(*ast.CallExpr)
			if !isCall || len(call.Args) != 1 {
				return true
			}
			selector, isSelector := call.Fun.(*ast.SelectorExpr)
			if !isSelector || selector.Sel.Name != "MustCompile" {
				return true
			}
			if pkg, isIdent := selector.X.(*ast.Ident); !isIdent || pkg.Name != "regexp" {
				return true
			}
			lit, isLit := call.Args[0].(*ast.BasicLit)
			require.True(t, isLit && lit.Kind == token.STRING)
			value, err := strconv.Unquote(lit.Value)
			require.NoError(t, err)
			patterns = append(patterns, value)
			return true
		})
	}
	return patterns
}
