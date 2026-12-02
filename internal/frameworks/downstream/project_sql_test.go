package downstream

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProjectSQL_StaticProjectionRules(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "project_sql.go", nil, 0)
	require.NoError(t, err)

	queries := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if !strings.HasSuffix(name.Name, "SQL") || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				require.True(t, ok, "query constant %s must be a string literal", name.Name)
				val, unquoteErr := strconv.Unquote(lit.Value)
				require.NoError(t, unquoteErr)
				queries[name.Name] = val
			}
		}
	}

	require.NotEmpty(t, queries)
	for name, sql := range queries {
		upper := strings.ToUpper(sql)
		require.NotContains(t, upper, "SELECT *", "query %s must use explicit column lists", name)
		require.NotContains(t, sql, ".*", "query %s must not use wildcard columns", name)
	}

	licensedQueries := []string{
		"releaseCheckSQL",
		"lawBasisSQL",
		"versionsSQL",
		"licensedControlsSQL",
		"edgesSQL",
	}
	forbiddenInLicensed := []string{
		"control_text",
		"title_original",
		"body",
		"notes",
		"tables",
		"mapping_evidence",
	}
	for _, name := range licensedQueries {
		sql, ok := queries[name]
		require.True(t, ok, "missing expected query constant %s", name)
		lower := strings.ToLower(sql)
		for _, term := range forbiddenInLicensed {
			require.NotContains(t, lower, term, "licensed-path query %s must not reference %s", name, term)
		}
	}

	require.Contains(t, strings.ToLower(queries["licensedControlsSQL"]), "v.access = 'licensed'")

	freeCtrl := strings.ToLower(queries["freeControlsSQL"])
	require.Contains(t, freeCtrl, "control_text")
	require.Contains(t, freeCtrl, "v.access = 'free'")

	freeEv := strings.ToLower(queries["freeEdgeEvidenceSQL"])
	require.Contains(t, freeEv, "e.licensed_version_ids = '{}'::bigint[]")
	require.Contains(t, freeEv, "fv.access = 'free'")
	require.Contains(t, freeEv, "tv.access = 'free'")
	require.NotContains(t, freeEv, "control_law")

	lawEv := strings.ToLower(queries["lawEdgeEvidenceSQL"])
	require.Contains(t, lawEv, "m.kind = 'control_law'")
	require.Contains(t, lawEv, "e.licensed_version_ids = '{}'::bigint[]")
}

func TestProject_RefusesInvalidArguments(t *testing.T) {
	_, err := Project(context.Background(), nil, "20990102")
	require.Error(t, err)

	_, err = Project(context.Background(), nil, "not-a-rel")
	require.Error(t, err)
}
