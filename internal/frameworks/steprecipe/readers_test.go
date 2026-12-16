package steprecipe_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestRecipeReaderMatrix(t *testing.T) {
	for path, name := range map[string]string{
		"apps/corpus/internal/cli/frameworks_release_row_recipes_integration_test.go": "TestFrameworksReleaseRow_RecipeReader",
		"apps/server/internal/releasecheck/frameworks_four_integration_test.go":       "TestFrameworksSmoke_ExactSteps",
		"internal/frameworks/build/database_integration_test.go":                      "TestOrderedExportRecipeReader",
		"internal/frameworks/build/step_numbers_test.go":                              "TestBuildRecipeReader",
		"internal/frameworks/downstream/project_integration_test.go":                  "TestProject_RecipeReader",
		"internal/frameworks/evaluate/step_numbers_integration_test.go":               "TestEvaluateRecipeReader",
		"internal/frameworks/releaserow/read_integration_test.go":                     "TestReadRecipeReader",
		"internal/releaseverify/frameworks_two_test.go":                               "TestSignedRecipeReader",
	} {
		tree, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "..", "..", path), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, decl := range tree.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != name {
				continue
			}
			for call := range ast.Preorder(fn.Body) {
				if expr, ok := call.(*ast.CallExpr); ok {
					if sel, ok := expr.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "CheckRecipeReader" {
						found = true
					}
				}
			}
		}
		if !found {
			t.Errorf("%s must run the recipe matrix", name)
		}
	}
}

type sqlException struct{ path, statement, reason string }

func TestRecipeReaderCoverage(t *testing.T) {
	exceptions := []sqlException{
		{"apps/corpus/internal/cli/eval_recipe.go", `SELECT retrieval_recipe FROM release WHERE singleton`, "Law evaluation reads the retrieval recipe from a country-specific database."},
		{"apps/corpus/internal/cli/release_row.go", `SELECT to_jsonb(r) - 'singleton' FROM release r WHERE singleton`, "The law CLI exports a whole release row from a separate database."},
		{"internal/corpusdb/release_changes_read_versions.go", `SELECT schema_version FROM release WHERE singleton`, "The law release_change_set projection reads only the schema version."},
		{
			"internal/lawreview/snapshot.go",
			`SELECT count(*) OVER (),country=$1 AND rel=$2 AND schema_version=$3,dense_recipe::text,chunk_recipe::text,lexical_recipe::text,retrieval_recipe::text FROM (SELECT * FROM public.release LIMIT 2) AS bounded_release`,
			"Restored law snapshot verifies the country and recipe bindings in the law database.",
		},
	}
	root := filepath.Join("..", "..", "..")
	scanReleaseQueries(t, root, func(path string, line int, sql string) {
		for i, e := range exceptions {
			if path == e.path && sql == e.statement {
				exceptions = slices.Delete(exceptions, i, i+1)
				return
			}
		}
		t.Errorf("%s:%d direct release SQL outside releaserow", path, line)
	})
	for _, e := range exceptions {
		t.Errorf("remove stale exception for %s (%s)", e.path, e.reason)
	}
}

func scanReleaseQueries(t *testing.T, root string, report func(string, int, string)) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if path != root {
				if entry.Name() == ".git" || entry.Name() == "vendor" || entry.Name() == "node_modules" {
					return filepath.SkipDir
				}
				if _, e := os.Stat(filepath.Join(path, "go.mod")); e == nil {
					return filepath.SkipDir
				} else if !os.IsNotExist(e) {
					return e
				}
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if filepath.ToSlash(filepath.Dir(rel)) == "internal/frameworks/releaserow" || rel == "internal/frameworks/releaserow/testfixture/update.go" {
			return nil
		}
		fs := token.NewFileSet()
		tree, err := parser.ParseFile(fs, path, nil, 0)
		if err != nil {
			return err
		}
		inspectQueries(tree, func(node ast.Node, sql string) { report(rel, fs.Position(node.Pos()).Line, sql) })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func sqlText(expr ast.Expr, depth int) string {
	if depth > 24 {
		return " "
	}
	switch x := expr.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			value, _ := strconv.Unquote(x.Value)
			return value
		}
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return sqlText(x.X, depth+1) + sqlText(x.Y, depth+1)
		}
	case *ast.ParenExpr:
		return sqlText(x.X, depth+1)
	case *ast.Ident:
		if x.Obj != nil {
			switch d := x.Obj.Decl.(type) {
			case *ast.ValueSpec:
				if len(d.Values) == 1 {
					return sqlText(d.Values[0], depth+1)
				}
			case *ast.AssignStmt:
				if len(d.Rhs) == 1 {
					return sqlText(d.Rhs[0], depth+1)
				}
			}
		}
	}
	return " "
}

func namesRelease(parent ast.Node, value string) bool {
	if !strings.Contains(strings.ToLower(value), "release") && !strings.Contains(strings.ToLower(value), `u&"`) {
		return false
	}
	tokens := sqlTokens(value)
	if call, ok := parent.(*ast.CallExpr); ok {
		for _, arg := range call.Args {
			lit, ok := arg.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			words := sqlTokens(sqlText(lit, 0))
			if !slices.Contains(words, "%") || sqlText(lit, 0) == value {
				continue
			}
			for _, word := range words {
				switch word {
				case "select", "from", "join", "into", "update", "insert", "delete", "copy", "table":
					return tableName(tokens).isRelease() || releaseStatement(append([]string{"select"}, tokens...))
				}
			}
		}
	}
	if !tableName(tokens).isRelease() {
		return false
	}
	bare := len(tokens) == 1 || len(tokens) > 2 && tokens[1] == "."
	switch x := parent.(type) {
	case *ast.CallExpr:
		if fn, ok := x.Fun.(*ast.SelectorExpr); ok {
			switch fn.Sel.Name {
			case "Sprintf", "Appendf", "Fprintf", "Query", "QueryRow", "Exec", "Queue", "WriteString", "Identifier":
				return bare
			}
		}
	case *ast.ValueSpec:
		return bare || x.Type == nil && tableWithAlias(tokens)
	case *ast.AssignStmt:
		return bare || tableWithAlias(tokens)
	case *ast.CompositeLit:
		if typ, ok := x.Type.(*ast.SelectorExpr); ok {
			return typ.Sel.Name == "Identifier"
		}
	}
	return false
}

func tableWithAlias(tokens []string) bool {
	return len(tokens) == 2 && len(tokens[1]) > 0 && wordByte(tokens[1][0]) || slices.Contains(tokens, "as") || slices.Contains(tokens, "where") || slices.Contains(tokens, "join")
}

func joinText(list *ast.CompositeLit, parent ast.Node) string {
	call, ok := parent.(*ast.CallExpr)
	if !ok {
		return ""
	}
	fn, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || fn.Sel.Name != "Join" {
		return ""
	}
	var parts []string
	for _, v := range list.Elts {
		parts = append(parts, sqlText(v, 0))
	}
	return strings.Join(parts, " ")
}

func inspectQueries(tree *ast.File, report func(ast.Node, string)) {
	ast.PreorderStack(tree, nil, func(node ast.Node, parents []ast.Node) bool {
		lit, ok := node.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		raw := sqlText(lit, 0)
		sql := raw
		var parent ast.Node
		for i := len(parents) - 1; i >= 0; i-- {
			parent = parents[i]
			switch x := parent.(type) {
			case *ast.ParenExpr:
				continue
			case *ast.BinaryExpr:
				if x.Op == token.ADD {
					sql = sqlText(x, 0)
					continue
				}
			case *ast.AssignStmt:
				if x.Tok == token.ADD_ASSIGN && len(x.Lhs) == 1 {
					sql = sqlText(x.Lhs[0], 0) + sql
				}
			case *ast.CompositeLit:
				if i > 0 && strings.Contains(strings.ToLower(raw), "release") {
					if joined := joinText(x, parents[i-1]); joined != "" {
						sql = joined
					}
				}
			}
			break
		}
		if releaseSQL(sql) || raw != sql && qualifiedRelease(sqlTokens(raw)) || namesRelease(parent, raw) {
			report(node, sql)
		}
		return true
	})
}

func TestReleaseQueryGuard(t *testing.T) {
	for _, sql := range []string{
		`SELECT * FROM release`, `SELECT DENSE_RECIPE FROM release`, `SELECT to_jsonb(r) FROM public.release AS r`,
		`SELECT r.retrieval_recipe FROM public.release AS r(country, scope)`,
		`SELECT public.release FROM audit_log AS "public"`,
		`SELECT taxonomy_version FROM public.release WHERE country=$1`,
		`PUBLIC.RELEASE`, `"public".release`, `public."release"`, `"public"."release"`,
		`alias: "public" /* qualifier */ . "release" AS r`, `SELECT * FROM "release"`,
		`SELECT * FROM PUBLIC."release"`, `SELECT * FROM public.RELEASE`,
		`U&"p\0075blic".U&"rel\0065ase"`, `public.U&"rel!0065ase" UESCAPE '!'`,
		`select row_to_json(r) from "public"."release" r`, `SELECT r.* FROM /* note */ ONLY public . release r`,
		`SELECT snapshot_recipe`, `SELECT rel FROM release WHERE singleton`,
		`%s FROM public.release r`, `SELECT * FROM release WHERE 'country' = 'vn'`,
		`WITH r AS (SELECT * FROM release) SELECT * FROM r`, `UPDATE release SET dense_recipe=$1`,
		`SELECT * FROM x JOIN public.release ON true`, `SELECT * FROM release; SELECT country FROM release`,
		`SELECT * FROM release -- country`, `SELECT 'country', r.* FROM release r`,
		`SELECT r.* FROM release r JOIN mapping_law_basis b ON b.country=$1`,
		`SELECT to_jsonb(r) FROM mapping_law_basis b, public.release r`, `SELECT * FROM release AS country`,
		`SELECT 'scope -- metadata',row_to_json(r) FROM release r`,
		`SELECT * FROM release WHERE 'and country=$1' IS NOT NULL`,
		`SELECT * FROM release WHERE $$AND country=$1$$ IS NOT NULL`,
		`SELECT * FROM release WHERE $tag$AND country=$1$tag$ IS NOT NULL`,
		`SELECT * FROM /* outer /* nested */ */ release WHERE E'and country=$1' IS NOT NULL`,
	} {
		if !releaseSQL(sql) {
			t.Errorf("accepted %q", sql)
		}
	}
	for _, sql := range []string{
		`SELECT country,rel,dense_recipe FROM release`, `SELECT taxonomy_version FROM release WHERE country=$1`,
		`SELECT * FROM archive.release`, `SELECT chunk_recipe FROM "archive"."release"`,
		`SELECT * FROM public."Release"`, `SELECT * FROM "Public".release`, `SELECT * FROM "Release"`,
		`SELECT * FROM "public.release"`, `SELECT * FROM "archive.public".release`, `SELECT * FROM public."rele""ase"`,
		`SELECT * FROM public.release$archive`, `SELECT * FROM public.U&"\0052elease"`,
		`'public.release'`, `/* public.release */`, `SELECT $$public.release$$`, `archive.release`,
		`SELECT rel FROM corpus_release`, `SELECT * FROM release_journal`, `SELECT * FROM frameworks_release`,
		`SELECT id, release, kind FROM issue_report`, `SELECT retrieval_recipe FROM other_table`,
		`SELECT r.snapshot_recipe FROM public.workshop r`, `SELECT 'SELECT * FROM release'`,
		`SELECT $$FROM release$$`, `SELECT * FROM other /* JOIN release */`,
	} {
		if releaseSQL(sql) {
			t.Errorf("refused %q", sql)
		}
	}
}

func TestReleaseQueryGuard_NewPackage(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "new", "reader")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	statements := []struct {
		code    string
		blocked bool
	}{
		{`const generated = "SELECT * FROM release"`, true},
		{`func relation() string { return "public.release" }`, true},
		{`func quoted() string { return "JOIN \"public\".\"release\" AS r" }`, true},
		{`const tableName = "prefix PUBLIC.release r"`, true},
		{`var record = struct{ table string }{table:"public.\"release\""}`, true},
		{`var archive = struct{ table string }{table:"archive.release"}`, false},
		{`func run(){`, false},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s FROM %s", "*", relation()))`, false},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s FROM %s", "*", "archive.release"))`, false},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s FROM %s", "*", "public.\"Release\""))`, false},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s FROM %s", "row_to_json(r)", "release r"))`, true},
		{`db.Query(ctx,"SELECT " + projection + " FROM " + "release")`, true},
		{`db.Query(ctx,"SELECT * FROM " + "public.release")`, true},
		{`db.Query(ctx,"SELECT * FROM " + "rele" + "ase")`, true},
		{`db.Query(ctx,"SELECT retrieval_recipe FROM other_table")`, false},
		{`db.Query(ctx,"SELECT * FROM release WHERE 'country=$1' IS NOT NULL")`, true},
		{`_,_=steprecipe.DecodeIndex(a,b,c)`, false},
		{`db.Query(ctx,fmt.Sprintf("%s FROM release r", projection))`, true},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s FROM %s", "to_jsonb(r)", ("release r")))`, true},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s FROM %s", "row_to_json(r)", "release"))`, true},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s FROM %s", "retrieval_recipe", "other_table"))`, false},
		{`db.Query(ctx,"SELECT retrieval_recipe" + " FROM other_table")`, false},
		{`db.Query(ctx,fmt.Sprintf("SELECT retrieval_recipe FROM %s", "other_table"))`, false},
		{`db.Query(ctx,strings.Join([]string{"SELECT * FROM", "release"}," "))`, true},
		{`const source = "release r"`, true},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s", "r.* FROM release r"))`, true},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s", "to_jsonb(r) FROM release r"))`, true},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s", "retrieval_recipe FROM other_table"))`, false},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s FROM %s", "*", "release r WHERE singleton"))`, true},
		{`const table = "release r WHERE singleton"`, true},
		{`db.Query(ctx,fmt.Sprintf("SELECT %s FROM %s", "*", "other_table"))`, false},
		{`q := "SELECT country=$1 AND taxonomy_version=$2 AND dense_recipe=$3"`, false},
		{"q += ` FROM release WHERE singleton`", false},
		{`stmt := "SELECT r.*"`, false},
		{"stmt += ` FROM release r`", true},
		{`}`, false},
	}
	lines := []string{"// Code generated by sqlc. DO NOT EDIT.", "package reader"}
	first := len(lines) + 1
	for _, stmt := range statements {
		lines = append(lines, stmt.code)
	}
	source := strings.Join(lines, "\n")
	for _, name := range []string{"reader.sql.go", "reader_test.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	found := map[int]bool{}
	scanReleaseQueries(t, root, func(path string, line int, _ string) {
		if path != "new/reader/reader.sql.go" {
			t.Errorf("unexpected path %s", path)
		}
		found[line] = true
	})
	for i, stmt := range statements {
		if found[i+first] != stmt.blocked {
			t.Errorf("blocked=%t for %s", found[i+first], stmt.code)
		}
	}
}
