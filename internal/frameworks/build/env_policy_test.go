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

func TestRepoEnvPolicy_NoProcessEnvMutationOrBuildEnvReads(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	checkedPackages := []string{
		"internal/frameworks/build",
		"internal/frameworks/ocr",
		"apps/corpus/internal/ocrcheck",
		"apps/corpus/internal/stage/build",
		"internal/lawreview",
		"apps/corpus/internal/cli",
		"internal/builderurl",
	}
	stageBuildStrict := map[string]bool{
		"apps/corpus/internal/stage/build/offline.go":  true,
		"apps/corpus/internal/stage/build/tool_env.go": true,
		"apps/corpus/internal/stage/build/dump.go":     true,
		"apps/corpus/internal/stage/build/restore.go":  true,
	}
	fset := token.NewFileSet()
	for _, pkg := range checkedPackages {
		dir := filepath.Join(root, filepath.FromSlash(pkg))
		err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if path != dir {
					return filepath.SkipDir
				}
				return nil
			}
			name := entry.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			if pkg == "apps/corpus/internal/cli" && !strings.HasPrefix(name, "frameworks") {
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
			isEdge := rel == "internal/frameworks/build/config.go"
			isStrict := pkg == "internal/frameworks/build" ||
				pkg == "internal/frameworks/ocr" ||
				pkg == "apps/corpus/internal/ocrcheck" ||
				pkg == "apps/corpus/internal/cli" ||
				stageBuildStrict[rel]
			imports := map[string]string{}
			for _, imp := range file.Imports {
				unquoted, unqErr := strconv.Unquote(imp.Path.Value)
				if unqErr != nil {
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
				if !ok {
					return true
				}
				impPath, ok := imports[ident.Name]
				if !ok {
					return true
				}
				fn := sel.Sel.Name
				pos := fset.Position(call.Pos())
				switch impPath {
				case "os":
					switch fn {
					case "Setenv", "Unsetenv", "Chdir":
						t.Errorf("forbidden %s.%s at %s:%d", ident.Name, fn, rel, pos.Line)
					case "Environ":
						if isStrict && !isEdge && rel != "apps/corpus/internal/stage/build/tool_env.go" && rel != "apps/corpus/internal/cli/frameworks_isolation.go" {
							t.Errorf("forbidden %s.Environ at %s:%d", ident.Name, rel, pos.Line)
						}
					case "Getenv", "LookupEnv":
						if pkg == "internal/frameworks/build" && !isEdge {
							t.Errorf("forbidden %s.%s outside config.go at %s:%d", ident.Name, fn, rel, pos.Line)
						}
						if (rel == "apps/corpus/internal/stage/build/tool_env.go" || rel == "internal/lawreview/restore.go") && fn != "Environ" {
							t.Errorf("forbidden %s.%s in tool file at %s:%d", ident.Name, fn, rel, pos.Line)
						}
						if isStrict && !isEdge && len(call.Args) > 0 {
							if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
								if key, kErr := strconv.Unquote(lit.Value); kErr == nil && strings.HasPrefix(key, "PG") {
									t.Errorf("forbidden %s.%s(%q) at %s:%d", ident.Name, fn, key, rel, pos.Line)
								}
							}
						}
					}
				case "os/exec":
					if fn == "LookPath" && isStrict && !isEdge {
						t.Errorf("forbidden %s.LookPath outside edge resolver at %s:%d", ident.Name, rel, pos.Line)
					}
				case "github.com/jackc/pgx/v5", "github.com/jackc/pgx/v5/pgconn", "github.com/jackc/pgx/v5/pgxpool":
					if fn == "ParseConfig" && isStrict && !isEdge {
						t.Errorf("forbidden %s.ParseConfig outside edge resolver at %s:%d", ident.Name, rel, pos.Line)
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

func TestRepoEnvPolicy_OnlyBuilderURLReadsPGSSLMODE(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	const owner = "internal/builderurl/"
	ownerReads := 0
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "testdata" || name == "work") {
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
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			if value, unqErr := strconv.Unquote(lit.Value); unqErr != nil || value != "PGSSLMODE" {
				return true
			}
			if strings.HasPrefix(rel, owner) {
				ownerReads++
				return true
			}
			t.Errorf("PGSSLMODE read outside %s at %s:%d", owner, rel, fset.Position(lit.Pos()).Line)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ownerReads == 0 {
		t.Fatalf("no PGSSLMODE read found in %s", owner)
	}
}
