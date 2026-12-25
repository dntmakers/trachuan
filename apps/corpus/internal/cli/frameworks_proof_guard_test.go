package cli

import (
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/proof"
	"github.com/stretchr/testify/require"
)

const (
	proofCLIDirectory      = "apps/corpus/internal/cli/"
	proofDatabaseDirectory = "apps/corpus/internal/proofdb/"
)

var proofDatabaseCalls = map[string][]string{
	"github.com/jackc/pgx/v5/pgxpool":                    {"New"},
	"github.com/jackc/pgx/v5":                            {"Connect"},
	"github.com/jackc/pgx/v5/pgconn":                     {"Connect"},
	"github.com/jackc/pgx/v5/stdlib":                     {""},
	"database/sql":                                       {"Open"},
	"danny.vn/trachuan/apps/corpus/internal/stage/build": {"WithDatabase", "WithTemporaryDatabase", "CreateTemporaryDatabase", "DropTemporaryDatabase"},
}

var ordinaryDatabaseNames = []string{"openFrameworkCalibration", "openFrameworkEvaluation", "newFrameworkDatabase", "frameworkDatabase"}

func proofDatabaseViolations(file *ast.File, inCLI bool) []string {
	var found []string
	prefixes := map[string][]string{}
	for _, spec := range file.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		banned, ok := proofDatabaseCalls[path]
		if !ok {
			continue
		}
		name := filepath.Base(path)
		if name == "v5" {
			name = "pgx"
		}
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "." {
			found = append(found, "dot import "+path)
		}
		prefixes[name] = banned
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SelectorExpr:
			if pkg, ok := node.X.(*ast.Ident); ok {
				for _, prefix := range prefixes[pkg.Name] {
					if strings.HasPrefix(node.Sel.Name, prefix) {
						found = append(found, pkg.Name+"."+node.Sel.Name)
					}
				}
			}
		case *ast.Ident:
			for _, prefix := range ordinaryDatabaseNames {
				if inCLI && strings.HasPrefix(node.Name, prefix) {
					found = append(found, node.Name)
				}
			}
		}
		return true
	})
	return found
}

func growthPoolViolations(file *ast.File) []string {
	var found []string
	accepts := func(value ast.Expr) bool {
		sel, ok := value.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == "OpenPool"
	}
	typeName := func(expr ast.Expr) string {
		switch t := expr.(type) {
		case *ast.Ident:
			return t.Name
		case *ast.SelectorExpr:
			return t.Sel.Name
		}
		return ""
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CompositeLit:
			if typeName(node.Type) != "GrowthBuildConfig" {
				return true
			}
			for _, element := range node.Elts {
				pair, ok := element.(*ast.KeyValueExpr)
				if !ok {
					found = append(found, "unkeyed literal")
					continue
				}
				if key, isName := pair.Key.(*ast.Ident); isName && key.Name == "OpenPool" && !accepts(pair.Value) {
					found = append(found, "literal value")
				}
			}
		case *ast.AssignStmt:
			for i, target := range node.Lhs {
				if sel, ok := target.(*ast.SelectorExpr); ok && sel.Sel.Name == "OpenPool" && (len(node.Lhs) != len(node.Rhs) || !accepts(node.Rhs[i])) {
					found = append(found, "assigned value")
				}
			}
		}
		return true
	})
	return found
}

func requiresProofTag(t *testing.T, path string) bool {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") {
			return false
		}
		if constraint.IsGoBuild(line) {
			expr, parseErr := constraint.Parse(line)
			require.NoError(t, parseErr)
			return !expr.Eval(func(tag string) bool { return tag != "frameworksproof" })
		}
	}
	return false
}

func parseProofSource(t *testing.T, path string, source any) *ast.File {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, source, parser.SkipObjectResolution)
	require.NoError(t, err)
	return file
}

func TestProofFiles_UseOnlyProofDatabases(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	files := map[string]bool{}
	for _, name := range proof.ImplementationFiles() {
		files[name] = true
	}
	local, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, name := range local {
		if !strings.HasSuffix(name, "_test.go") && requiresProofTag(t, name) {
			files[proofCLIDirectory+name] = true
		}
	}
	require.True(t, files[proofCLIDirectory+"frameworks_proof_database.go"])
	require.True(t, files[proofCLIDirectory+"frameworks_proof_enabled.go"])
	for name := range files {
		if strings.HasPrefix(name, proofDatabaseDirectory) {
			continue
		}
		file := parseProofSource(t, filepath.Join(root, name), nil)
		require.Empty(t, proofDatabaseViolations(file, strings.HasPrefix(name, proofCLIDirectory)), name)
	}
}

func TestGrowthPools_ComeFromProofResources(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	checked := 0
	for _, dir := range []string{"apps", "internal"} {
		require.NoError(t, filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && (entry.Name() == "node_modules" || strings.HasPrefix(entry.Name(), ".")) {
				return filepath.SkipDir
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil || !strings.Contains(string(data), "OpenPool") && !strings.Contains(string(data), "GrowthBuildConfig") {
				return readErr
			}
			checked++
			require.Empty(t, growthPoolViolations(parseProofSource(t, path, data)), path)
			return nil
		}))
	}
	require.Positive(t, checked)
}

func TestProofGuards_ReportPlantedCalls(t *testing.T) {
	const header = "package cli\nimport (\n\"github.com/jackc/pgx/v5\"\npool \"github.com/jackc/pgx/v5/pgxpool\"\nlawbuild \"danny.vn/trachuan/apps/corpus/internal/stage/build\"\n)\n"
	for body, want := range map[string]string{
		"func f() { openFrameworkCalibration() }":                                 "openFrameworkCalibration",
		"func f() { openFrameworkCalibrationWithQuery() }":                        "openFrameworkCalibrationWithQuery",
		"var f = openFrameworkEvaluation":                                         "openFrameworkEvaluation",
		"func f() { newFrameworkDatabaseWithConfig() }":                           "newFrameworkDatabaseWithConfig",
		"var f = &frameworkDatabase{}":                                            "frameworkDatabase",
		"func f() { pool.New() }":                                                 "pool.New",
		"func f() { pool.NewWithConfig() }":                                       "pool.NewWithConfig",
		"var f = pgx.ConnectConfig":                                               "pgx.ConnectConfig",
		"func f() { lawbuild.WithTemporaryDatabase() }":                           "lawbuild.WithTemporaryDatabase",
		"func f(session *proofdb.Session) { session.WithDatabase() }":             "",
		"func f(c *pgx.Conn, p *pool.Pool) { lawbuild.DumpDatabase(); p.Ping() }": "",
	} {
		got := proofDatabaseViolations(parseProofSource(t, "planted.go", header+body), true)
		if want == "" {
			require.Empty(t, got, body)
			continue
		}
		require.Equal(t, []string{want}, got, body)
	}
	for body, want := range map[string]bool{
		"var f = proof.GrowthBuildConfig{OpenPool: resources.OpenPool}":             false,
		"var f = proof.GrowthBuildConfig{}":                                         false,
		"var f = proof.GrowthBuildConfig{OpenPool: open}":                           true,
		"var f = GrowthBuildConfig{OpenPool: func() {}}":                            true,
		"var f = GrowthBuildConfig{work}":                                           true,
		"func f(cfg proof.GrowthBuildConfig) { cfg.OpenPool = open }":               true,
		"func f(cfg proof.GrowthBuildConfig) { cfg.OpenPool = resources.OpenPool }": false,
	} {
		require.Equal(t, want, len(growthPoolViolations(parseProofSource(t, "planted.go", "package cli\n"+body))) > 0, body)
	}
}
