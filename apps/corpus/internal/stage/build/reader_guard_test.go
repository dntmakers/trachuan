package build

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestLawBuildRecordReaderGuard(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "..")
	allowed := map[string]bool{
		"apps/corpus/internal/stage/build/record_reader.go": true,
	}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && (entry.Name() == ".git" || entry.Name() == "node_modules" || entry.Name() == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if allowed[rel] {
			return nil
		}
		tree, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, decl := range tree.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			names := map[string]bool{}
			ast.Inspect(fn, func(n ast.Node) bool {
				if field, ok := n.(*ast.Field); ok && buildRecordType(field.Type) {
					for _, name := range field.Names {
						names[name.Name] = true
					}
				}
				if assign, ok := n.(*ast.AssignStmt); ok && len(assign.Lhs) == len(assign.Rhs) {
					for i, value := range assign.Rhs {
						isRecord := false
						if lit, ok := value.(*ast.CompositeLit); ok {
							isRecord = buildRecordType(lit.Type)
						}
						if call, ok := value.(*ast.CallExpr); ok && len(call.Args) == 1 {
							if name, ok := call.Fun.(*ast.Ident); ok && name.Name == "new" {
								isRecord = buildRecordType(call.Args[0])
							}
						}
						if id, ok := assign.Lhs[i].(*ast.Ident); ok && isRecord {
							names[id.Name] = true
						}
					}
				}
				v, ok := n.(*ast.ValueSpec)
				if !ok || v.Type == nil {
					return true
				}
				typeName := ""
				switch typ := v.Type.(type) {
				case *ast.Ident:
					typeName = typ.Name
				case *ast.SelectorExpr:
					typeName = typ.Sel.Name
				}
				if typeName == "BuildRecord" {
					for _, name := range v.Names {
						names[name.Name] = true
					}
				}
				return true
			})
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || (sel.Sel.Name != "Unmarshal" && sel.Sel.Name != "Decode") {
					return true
				}
				for _, arg := range call.Args {
					if id, ok := arg.(*ast.Ident); ok && names[id.Name] {
						t.Errorf("%s:%s decodes BuildRecord outside its reader", rel, fn.Name.Name)
					}
					if ctor, ok := arg.(*ast.CallExpr); ok && len(ctor.Args) == 1 && buildRecordType(ctor.Args[0]) {
						t.Errorf("%s:%s decodes BuildRecord outside its reader", rel, fn.Name.Name)
					}
					ptr, ok := arg.(*ast.UnaryExpr)
					if !ok || ptr.Op != token.AND {
						continue
					}
					if id, ok := ptr.X.(*ast.Ident); ok && names[id.Name] {
						t.Errorf("%s:%s decodes BuildRecord outside its reader", rel, fn.Name.Name)
					}
					if lit, ok := ptr.X.(*ast.CompositeLit); ok && buildRecordType(lit.Type) {
						t.Errorf("%s:%s decodes BuildRecord outside its reader", rel, fn.Name.Name)
					}
				}
				return true
			})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func buildRecordType(expr ast.Expr) bool {
	switch typ := expr.(type) {
	case *ast.Ident:
		return typ.Name == "BuildRecord"
	case *ast.SelectorExpr:
		return typ.Sel.Name == "BuildRecord"
	case *ast.StarExpr:
		return buildRecordType(typ.X)
	}
	return false
}

func lawSelectsRecipe(text string) bool {
	wholeRelease := regexp.MustCompile(`(?is)\bselect\s+(?:\*|to_jsonb\s*\(|row_to_json\s*\().*?\bfrom\s+(?:public\.)?release(?:\s|$|[;,)])`)
	textLower := strings.ToLower(text)
	return strings.Contains(textLower, "select") && (strings.Contains(textLower, "dense_recipe") || strings.Contains(textLower, "chunk_recipe") || strings.Contains(textLower, "lexical_recipe") || strings.Contains(textLower, "retrieval_recipe") || wholeRelease.MatchString(text))
}

func TestLawReleaseRecipeSQLCase(t *testing.T) {
	if !lawSelectsRecipe("SELECT DENSE_RECIPE FROM release") {
		t.Fatal("uppercase recipe identifier escaped guard")
	}
}

func TestLawReleaseRecipeColumnsGuard(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "..")
	exceptions := map[string]struct{ statement, reason string }{
		"internal/retrieval/release.go":                          {"SELECT country, rel, schema_version, taxonomy_version, dense_recipe, chunk_recipe, lexical_recipe, retrieval_recipe, lexical_stats, source_manifest_hash, build_input_hash, build_recipe_hash, evaluation_summary, built_at FROM release WHERE singleton", "Serving release reader validates its own law row"},
		"apps/corpus/internal/cli/eval_recipe.go":                {"SELECT retrieval_recipe FROM release WHERE singleton", "Evaluation reads the law retrieval recipe"},
		"apps/corpus/internal/cli/release_row.go":                {"SELECT to_jsonb(r) - 'singleton' FROM release r WHERE singleton", "CLI exports the law release row"},
		"internal/lawreview/snapshot.go":                         {"SELECT count(*) OVER (),country=$1 AND rel=$2 AND schema_version=$3,dense_recipe::text,chunk_recipe::text,lexical_recipe::text,retrieval_recipe::text FROM (SELECT * FROM public.release LIMIT 2) AS bounded_release", "Restore validates law snapshot bindings"},
		"apps/corpus/internal/stage/build/release_recipe_row.go": {"SELECT country=$1 AND rel=$2 AND schema_version=$3 AND taxonomy_version=$4 AND lexical_stats=$5::jsonb AND source_manifest_hash=$6 AND build_input_hash=$7 AND build_recipe_hash=$8 AND built_at=$9 AND (NOT $10::boolean OR evaluation_summary=$11::jsonb), dense_recipe::text, chunk_recipe::text, lexical_recipe::text, retrieval_recipe::text FROM release WHERE singleton", "Central build release recipe reader"},
		"internal/frameworks/releaserow/read.go":                 {"SELECT singleton,kind,rel,schema_version,versions_sealed,\n snapshot_recipe,parse_recipe,relate_recipe,chunk_recipe,embed_recipe,\n dense_recipe,lexical_recipe,retrieval_recipe", "Frameworks release row has its own reader"},
	}
	seen := map[string]bool{}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && (entry.Name() == ".git" || entry.Name() == "node_modules" || entry.Name() == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		tree, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, unquoteErr := strconv.Unquote(lit.Value)
			if unquoteErr != nil {
				return true
			}
			if !lawSelectsRecipe(text) {
				return true
			}
			if allowed, ok := exceptions[rel]; !ok || allowed.statement != text || allowed.reason == "" || seen[rel] {
				t.Errorf("%s reads recipe columns outside an exact exception", rel)
			} else {
				seen[rel] = true
			}
			return true
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for path := range exceptions {
		if !seen[path] {
			t.Errorf("stale recipe-column exception: %s", path)
		}
	}
}
