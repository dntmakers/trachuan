package build

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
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
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			rel = filepath.ToSlash(rel)
			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				t.Fatalf("parse %s: %v", rel, parseErr)
			}
			osAliases := map[string]bool{}
			for _, imp := range file.Imports {
				if imp.Path.Value == `"os"` {
					alias := "os"
					if imp.Name != nil {
						alias = imp.Name.Name
					}
					osAliases[alias] = true
				}
			}
			if len(osAliases) == 0 {
				return nil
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
				if !ok || !osAliases[ident.Name] {
					return true
				}
				fn := sel.Sel.Name
				pos := fset.Position(call.Pos())
				switch fn {
				case "Setenv", "Unsetenv", "Chdir":
					t.Errorf("forbidden %s.%s at %s:%d", ident.Name, fn, rel, pos.Line)
				case "Getenv", "LookupEnv", "Environ":
					if pkg == "internal/frameworks/build" && rel != "internal/frameworks/build/config.go" {
						t.Errorf("forbidden %s.%s outside config.go at %s:%d", ident.Name, fn, rel, pos.Line)
					}
					if (rel == "apps/corpus/internal/stage/build/tool_env.go" || rel == "internal/lawreview/restore.go") && fn != "Environ" {
						t.Errorf("forbidden %s.%s in tool file at %s:%d", ident.Name, fn, rel, pos.Line)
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
