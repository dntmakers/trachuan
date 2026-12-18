package build

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func envReadCall(call *ast.CallExpr, imports map[string]string) (string, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok || imports[ident.Name] != "os" {
		return "", false
	}
	switch sel.Sel.Name {
	case "Getenv", "LookupEnv":
		if len(call.Args) == 1 {
			if lit, isLit := call.Args[0].(*ast.BasicLit); isLit && lit.Kind == token.STRING {
				if key, err := strconv.Unquote(lit.Value); err == nil {
					return key, true
				}
			}
		}
		return "", true
	case "Environ":
		return "", true
	}
	return "", false
}

func importAliases(file *ast.File) map[string]string {
	imports := map[string]string{}
	for _, imp := range file.Imports {
		unquoted, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		alias := filepath.Base(unquoted)
		if unquoted == "github.com/jackc/pgx/v5" {
			alias = "pgx"
		}
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		imports[alias] = unquoted
	}
	return imports
}

func TestRepoEnvPolicy_EdgeOwnsPerBuildEnvironmentReads(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	pgOwner := "internal/builderurl/env.go"
	edgeOwners := map[string]bool{
		"internal/frameworks/build/config.go":              true,
		"apps/corpus/internal/cli/frameworks.go":           true,
		"apps/corpus/internal/cli/frameworks_isolation.go": true,
	}
	scopes := []string{
		"internal/frameworks",
		"internal/builderurl",
		"internal/lawreview",
		"apps/corpus/internal/ocrcheck",
		"apps/corpus/internal/ocrvision",
		"apps/corpus/internal/stage/build",
		"apps/corpus/internal/cli",
	}
	fset := token.NewFileSet()
	pgReads := 0
	for _, scope := range scopes {
		dir := filepath.Join(root, filepath.FromSlash(scope))
		err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			name := entry.Name()
			if entry.IsDir() {
				if path != dir && scope != "internal/frameworks" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			if scope == "apps/corpus/internal/cli" && !strings.HasPrefix(name, "frameworks") {
				return nil
			}
			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				t.Fatalf("parse %s: %v", rel, parseErr)
			}
			imports := importAliases(file)
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				key, isRead := envReadCall(call, imports)
				if !isRead {
					return true
				}
				line := fset.Position(call.Pos()).Line
				switch {
				case strings.HasPrefix(key, "PG"):
					pgReads++
					if rel != pgOwner {
						t.Errorf("PostgreSQL environment read %s outside %s at %s:%d", key, pgOwner, rel, line)
					}
				case strings.HasPrefix(key, "FRAMEWORKS_"), strings.HasPrefix(key, "CORPUS_BUILDER_"), strings.HasPrefix(key, "CORPUS_PG_"):
					if !edgeOwners[rel] {
						t.Errorf("per-build environment read %s outside the edge at %s:%d", key, rel, line)
					}
				case key == "" && strings.HasPrefix(rel, "internal/builderurl/") && rel != pgOwner:
					t.Errorf("builderurl reads the environment outside %s at %s:%d", pgOwner, rel, line)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if pgReads == 0 {
		t.Fatalf("no PostgreSQL environment read found in %s", pgOwner)
	}
}

func TestRepoEnvPolicy_EveryBuilderConnectionParseReadsEnvironmentFirst(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "builderurl"))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		file, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", path, parseErr)
		}
		imports := importAliases(file)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			parses, reads := false, false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, isCall := n.(*ast.CallExpr)
				if !isCall {
					return true
				}
				switch fun := call.Fun.(type) {
				case *ast.SelectorExpr:
					if ident, isIdent := fun.X.(*ast.Ident); isIdent && fun.Sel.Name == "ParseConfig" && strings.HasPrefix(imports[ident.Name], "github.com/jackc/pgx/v5") {
						parses = true
					}
				case *ast.Ident:
					if fun.Name == "readEnv" {
						reads = true
					}
				}
				return true
			})
			if parses {
				checked++
				if !reads {
					t.Errorf("%s parses a connection without calling readEnv", fn.Name.Name)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 3 {
		t.Fatalf("expected Canonical, ConnConfig and PoolConfig to parse connections, found %d functions", checked)
	}
}

func TestRepoEnvPolicy_BuilderConnectionsParseThroughBuilderURL(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{
		"apps/corpus/internal/cli/builder_pool.go": true,
	}
	scopes := []string{
		"internal/frameworks",
		"internal/lawreview",
		"apps/corpus/internal/stage/build",
		"apps/corpus/internal/stage/eval",
		"apps/corpus/internal/stage/evidence",
		"apps/corpus/internal/proofdb",
		"apps/corpus/internal/worker",
		"apps/corpus/internal/cli",
	}
	fset := token.NewFileSet()
	for _, scope := range scopes {
		dir := filepath.Join(root, filepath.FromSlash(scope))
		err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			name := entry.Name()
			if entry.IsDir() {
				if path != dir && scope != "internal/frameworks" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				t.Fatalf("parse %s: %v", rel, parseErr)
			}
			imports := importAliases(file)
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				ident, ok := sel.X.(*ast.Ident)
				if !ok || !strings.HasPrefix(imports[ident.Name], "github.com/jackc/pgx/v5") {
					return true
				}
				line := fset.Position(call.Pos()).Line
				switch sel.Sel.Name {
				case "ParseConfig":
					if !allowed[rel] {
						t.Errorf("direct %s.ParseConfig at %s:%d: parse the builder URL through builderurl", ident.Name, rel, line)
					}
				case "Connect", "New":
					if scope != "apps/corpus/internal/cli" {
						t.Errorf("direct %s.%s at %s:%d: connect from a builderurl configuration", ident.Name, sel.Sel.Name, rel, line)
						return true
					}
					for _, arg := range call.Args {
						ast.Inspect(arg, func(inner ast.Node) bool {
							if field, isField := inner.(*ast.SelectorExpr); isField && (field.Sel.Name == "BuilderURL" || field.Sel.Name == "BuilderDatabaseURL") {
								t.Errorf("direct %s.%s of the builder URL at %s:%d", ident.Name, sel.Sel.Name, rel, line)
							}
							return true
						})
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
