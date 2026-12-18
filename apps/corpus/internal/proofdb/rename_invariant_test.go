//go:build frameworksproof

package proofdb

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var shellShebang = regexp.MustCompile(`^#!\S*(/|\s)(env\s+)?(ba|z|da|k)?sh\b`)

func renameSourceKind(rel string, head []byte) string {
	base, ext := filepath.Base(rel), filepath.Ext(rel)
	switch {
	case ext == ".go" && !strings.HasSuffix(base, "_test.go"):
		return "go"
	case ext == ".sql":
		return "sql"
	case ext == ".sh" || ext == ".bash" || ext == ".zsh":
		return "shell"
	case base == "Makefile" || base == "GNUmakefile" || base == "makefile" || ext == ".mk":
		return "make"
	case (ext == ".yml" || ext == ".yaml") && (strings.HasPrefix(rel, ".github/") || strings.HasPrefix(rel, "deploy/")):
		return "yaml"
	case ext == "" && shellShebang.Match(head):
		return "shell"
	}
	return ""
}

func fileHead(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 128)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return head[:n], nil
}

func TestProofNames_CannotBeRenamedByRepository(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	require.NoError(t, err)
	const databaseFile = "apps/corpus/internal/stage/build/database.go"
	var sites, patterns []string
	kinds := map[string]int{}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != root && ((strings.HasPrefix(name, ".") && name != ".github") || name == "node_modules" || name == "work") {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		var head []byte
		if filepath.Ext(rel) == "" {
			var headErr error
			if head, headErr = fileHead(path); headErr != nil {
				return headErr
			}
		}
		kind := renameSourceKind(rel, head)
		if kind == "" {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		kinds[kind]++
		matches := renameMatches(kind, data)
		if kind != "go" {
			for range matches {
				sites = append(sites, rel)
			}
			return nil
		}
		fset := token.NewFileSet()
		parsed, parseErr := parser.ParseFile(fset, path, data, parser.SkipObjectResolution)
		if parseErr != nil {
			return parseErr
		}
		if rel == databaseFile {
			patterns = renamePatterns(t, parsed)
		}
		for _, match := range matches {
			function := ""
			for _, decl := range parsed.Decls {
				fn, isFunc := decl.(*ast.FuncDecl)
				if isFunc && fn.Recv == nil && fset.Position(fn.Pos()).Offset <= match[0] && match[1] <= fset.Position(fn.End()).Offset {
					function = fn.Name.Name
				}
			}
			sites = append(sites, rel+":"+function)
		}
		return nil
	})
	require.NoError(t, err)
	require.Greater(t, kinds["go"], 100)
	for _, kind := range []string{"sql", "shell", "make", "yaml"} {
		require.Positive(t, kinds[kind], kind)
	}
	require.Equal(t, []string{databaseFile + ":renameToFinal"}, sites)
	expected := []string{`^corpus_tmp_[a-z]{2}_[0-9a-f]{24}$`, `^corpus_[a-z]{2}_[0-9]{8}(_[0-9]{1,2})?$`}
	require.Equal(t, expected, patterns)
	data, err := os.ReadFile(filepath.Join(root, databaseFile))
	require.NoError(t, err)
	for _, pattern := range expected {
		require.True(t, bytes.Contains(data, []byte("regexp.MustCompile(`"+pattern+"`)")))
		for _, name := range []string{"frameworks_proof_0123456789abcdef0123456789abcdef_0", "frameworks_proof_ffffffffffffffffffffffffffffffff_4294967295"} {
			require.False(t, regexp.MustCompile(pattern).MatchString(name))
		}
	}
}

func TestRenameSourceKind_SelectsSources(t *testing.T) {
	for rel, kind := range map[string]string{
		"apps/corpus/internal/stage/build/database.go": "go",
		"apps/corpus/migrations/00001_init.sql":        "sql",
		"scripts/itest.sh":                             "shell",
		"deploy/host/run.bash":                         "shell",
		"Makefile":                                     "make",
		"deploy/host/compose.yaml":                     "yaml",
		".github/workflows/ci.yml":                     "yaml",
		"deploy/host/invented":                         "shell",
		"apps/corpus/internal/proofdb/session_test.go": "",
		"apps/web/config.yml":                          "",
		"docs/notes.md":                                "",
	} {
		data := []byte("")
		if rel == "deploy/host/invented" {
			data = []byte("#!/usr/bin/env bash\n")
		}
		require.Equal(t, kind, renameSourceKind(rel, data), rel)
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

var findRename = regexp.MustCompile(`(?i)\brename(?:\s|/\*(?s:.*?)\*/|--[^\n]*\n)+to\b`)

func foldStrings(expr ast.Expr) (string, bool) {
	switch node := expr.(type) {
	case *ast.BasicLit:
		if node.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(node.Value)
		return value, err == nil
	case *ast.ParenExpr:
		return foldStrings(node.X)
	case *ast.BinaryExpr:
		if node.Op != token.ADD {
			return "", false
		}
		left, leftOK := foldStrings(node.X)
		right, rightOK := foldStrings(node.Y)
		return left + right, leftOK && rightOK
	}
	return "", false
}

func foldedChains(fset *token.FileSet, data []byte) (spans [][]int, decoded []string) {
	file, err := parser.ParseFile(fset, "", data, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil
	}
	ast.Inspect(file, func(node ast.Node) bool {
		expr, isExpr := node.(ast.Expr)
		if _, isLit := node.(*ast.BasicLit); isExpr && !isLit {
			value, ok := foldStrings(expr)
			if !ok {
				return true
			}
			spans = append(spans, []int{fset.Position(node.Pos()).Offset, fset.Position(node.End()).Offset})
			decoded = append(decoded, value)
			return false
		}
		return true
	})
	return spans, decoded
}

func renameMatches(kind string, data []byte) [][]int {
	if kind != "go" {
		return findRename.FindAllIndex(data, -1)
	}
	fset := token.NewFileSet()
	file := fset.AddFile("", -1, len(data))
	var scan scanner.Scanner
	scan.Init(file, data, nil, 0)
	chains, folded := foldedChains(token.NewFileSet(), data)
	var literals, matches [][]int
	for i, value := range folded {
		for range findRename.FindAllStringIndex(value, -1) {
			matches = append(matches, chains[i])
		}
	}
	for {
		pos, tok, literal := scan.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.STRING {
			continue
		}
		start := file.Offset(pos)
		span := []int{start, start + len(literal)}
		literals = append(literals, span)
		if within(chains, start) {
			continue
		}
		decoded, err := strconv.Unquote(literal)
		if err != nil {
			decoded = literal
		}
		for range findRename.FindAllStringIndex(decoded, -1) {
			matches = append(matches, span)
		}
	}
	for _, match := range findRename.FindAllIndex(data, -1) {
		if !within(literals, match[0]) {
			matches = append(matches, match)
		}
	}
	return matches
}

func within(spans [][]int, offset int) bool {
	for _, span := range spans {
		if span[0] <= offset && offset < span[1] {
			return true
		}
	}
	return false
}

func TestRenameMatches_DecodesGoStrings(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		want         int
	}{
		{"tab", `var q = "ALTER DATABASE x RENAME\tTO y"`, 1},
		{"hex", `var q = "ALTER DATABASE x RENAME\x20TO y"`, 1},
		{"newline", `var q = "ALTER DATABASE x RENAME\nTO y"`, 1},
		{"raw", "var q = `ALTER DATABASE x RENAME TO y`", 1},
		{"interpreted", `var q = "ALTER DATABASE x RENAME TO y"`, 1},
		{"twice", `var q = "ALTER DATABASE x RENAME TO y; ALTER DATABASE y RENAME\tTO z"`, 2},
		{"comment", "// ALTER DATABASE x RENAME TO y\nvar q = 1", 1},
		{"rune", `var q = 'r'`, 0},
		{"unrelated", `var q = "RENAME x TO y"`, 0},
		{"concatenation", `var q = "ALTER DATABASE x RENAME " + "TO y"`, 1},
		{"concatenation_chain", `var q = "ALTER DATABASE x " + "RENAME" + " " + "TO y"`, 1},
		{"concatenation_escapes", "var q = \"ALTER DATABASE x RENAME\" + \"\\tTO y\"", 1},
		{"concatenation_raw", "var q = \"ALTER DATABASE x RENAME \" + `TO y`", 1},
		{"concatenation_nested", `var q = ("ALTER DATABASE x RENAME " + ("T" + ("O y")))`, 1},
		{"concatenation_counted_once", `var q = "RENAME TO a; " + "RENAME TO b"`, 2},
		{"concatenation_with_variable", `var q = "RENAME " + x + "TO y"`, 0},
		{"block_comment", `var q = "ALTER DATABASE x RENAME/**/TO y"`, 1},
		{"block_comment_lines", "var q = `ALTER DATABASE x RENAME /* a\nb */ TO y`", 1},
		{"line_comment", `var q = "ALTER DATABASE x RENAME -- c\nTO y"`, 1},
		{"line_comment_concatenation", `var q = "ALTER DATABASE x RENAME -- c" + "\nTO y"`, 1},
		{"comment_without_to", `var q = "ALTER DATABASE x RENAME /* TO */ y"`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte("package p\n" + tc.source + "\n")
			require.Len(t, renameMatches("go", data), tc.want)
		})
	}
}
