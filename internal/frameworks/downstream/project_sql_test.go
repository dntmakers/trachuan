package downstream

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	sqlStatementPattern = regexp.MustCompile(`(?is)\b(?:select\b.+\bfrom|insert\s+into|update\b.+\bset|delete\s+from|create\s+table|alter\s+table|drop\s+table)\b`)
	sqlTableRefPattern  = regexp.MustCompile(`(?i)\b(?:from|join)\s+([a-z0-9_."]+)`)
	sqlWordOrPattern    = regexp.MustCompile(`(?i)\bor\b`)
)

func normalizeWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func whereClause(sql string) string {
	lower := strings.ToLower(normalizeWhitespace(sql))
	idx := strings.Index(lower, " where ")
	if idx < 0 {
		return ""
	}
	rest := lower[idx+len(" where "):]
	if ord := strings.Index(rest, " order by "); ord >= 0 {
		rest = rest[:ord]
	}
	return rest
}

func TestProjectSQL_StaticProjectionRules(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)

	fset := token.NewFileSet()
	queries := map[string]string{}

	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, parseErr := parser.ParseFile(fset, name, nil, 0)
		require.NoError(t, parseErr)

		if name != "project_sql.go" {
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val, unquoteErr := strconv.Unquote(lit.Value)
				require.NoError(t, unquoteErr)
				require.False(t, sqlStatementPattern.MatchString(val), "non-test file %s must not contain SQL statement literal", name)
				return true
			})
			continue
		}

		constLits := map[*ast.BasicLit]bool{}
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
				for i, ident := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok {
						require.False(t, name == "project_sql.go" || strings.HasSuffix(ident.Name, "SQL"), "%s in %s must be one string literal", ident.Name, name)
						continue
					}
					if lit.Kind != token.STRING {
						continue
					}
					val, unquoteErr := strconv.Unquote(lit.Value)
					require.NoError(t, unquoteErr)
					if sqlStatementPattern.MatchString(val) || strings.HasSuffix(ident.Name, "SQL") {
						constLits[lit] = true
						queries[ident.Name] = val
					}
				}
			}
		}

		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING || constLits[lit] {
				return true
			}
			val, unquoteErr := strconv.Unquote(lit.Value)
			require.NoError(t, unquoteErr)
			require.False(t, sqlStatementPattern.MatchString(val), "SQL literal in project_sql.go must be a package constant")
			return true
		})
	}

	require.NotEmpty(t, queries)
	for name, sql := range queries {
		upper := strings.ToUpper(sql)
		require.NotContains(t, upper, "SELECT *", "query %s must use explicit column lists", name)
		require.NotContains(t, sql, ".*", "query %s must not use wildcard columns", name)

		matches := sqlTableRefPattern.FindAllStringSubmatch(sql, -1)
		require.NotEmpty(t, matches, "query %s must reference at least one table", name)
		for _, m := range matches {
			require.True(t, strings.HasPrefix(strings.ToLower(m[1]), "public."), "query %s table %q must be schema-qualified with public.", name, m[1])
		}

		lower := strings.ToLower(sql)
		if name != "freeControlsSQL" {
			for _, term := range []string{"control_text", "title_original", "body", "notes", "tables"} {
				require.NotContains(t, lower, term, "query %s must not reference %s", name, term)
			}
		}
		if name != "freeEdgeEvidenceSQL" && name != "lawEdgeEvidenceSQL" {
			require.NotContains(t, lower, "mapping_evidence", "query %s must not reference mapping_evidence", name)
		}
	}

	licCtrl := strings.ToLower(normalizeWhitespace(queries["licensedControlsSQL"]))
	require.Contains(t, licCtrl, "from public.control c")
	require.Contains(t, licCtrl, "join public.framework_version v on v.id = c.version_id")
	require.Contains(t, whereClause(licCtrl), "v.access = 'licensed'")
	require.False(t, sqlWordOrPattern.MatchString(whereClause(licCtrl)), "licensedControlsSQL WHERE clause must not use OR")

	freeCtrl := strings.ToLower(normalizeWhitespace(queries["freeControlsSQL"]))
	require.Contains(t, freeCtrl, "from public.control c")
	require.Contains(t, freeCtrl, "join public.framework_version v on v.id = c.version_id")
	require.Contains(t, freeCtrl, "left join public.control_text t on t.control_id = c.id")
	require.Contains(t, whereClause(freeCtrl), "v.access = 'free'")
	require.False(t, sqlWordOrPattern.MatchString(whereClause(freeCtrl)), "freeControlsSQL WHERE clause must not use OR")

	freeEv := strings.ToLower(normalizeWhitespace(queries["freeEdgeEvidenceSQL"]))
	require.Contains(t, freeEv, "from public.mapping_evidence e")
	require.Contains(t, freeEv, "join public.control_mapping m on m.id = e.mapping_id and m.kind = e.kind")
	require.Contains(t, freeEv, "join public.framework_version fv on fv.id = m.from_version_id")
	require.Contains(t, freeEv, "join public.framework_version tv on tv.id = m.to_version_id")
	freeEvWhere := whereClause(freeEv)
	require.Contains(t, freeEvWhere, "m.resolved")
	require.Contains(t, freeEvWhere, "e.licensed_version_ids = '{}'::bigint[]")
	require.Contains(t, freeEvWhere, "fv.access = 'free'")
	require.Contains(t, freeEvWhere, "tv.access = 'free'")
	require.NotContains(t, freeEv, "control_law")
	require.False(t, sqlWordOrPattern.MatchString(freeEvWhere), "freeEdgeEvidenceSQL WHERE clause must not use OR")

	lawEv := strings.ToLower(normalizeWhitespace(queries["lawEdgeEvidenceSQL"]))
	require.Contains(t, lawEv, "from public.mapping_evidence e")
	require.Contains(t, lawEv, "join public.control_mapping m on m.id = e.mapping_id and m.kind = e.kind")
	lawEvWhere := whereClause(lawEv)
	require.Contains(t, lawEvWhere, "m.kind = 'control_law'")
	require.Contains(t, lawEvWhere, "m.source = 'reviewed-knowledge'")
	require.Contains(t, lawEvWhere, "m.relation = 'related'")
	require.Contains(t, lawEvWhere, "m.resolved")
	require.Contains(t, lawEvWhere, "e.licensed_version_ids = '{}'::bigint[]")
	require.Contains(t, lawEvWhere, "e.text_source is null")
	require.False(t, sqlWordOrPattern.MatchString(lawEvWhere), "lawEdgeEvidenceSQL WHERE clause must not use OR")
}

func TestProject_RefusesInvalidArguments(t *testing.T) {
	_, err := Project(context.Background(), nil, "20990102")
	require.Error(t, err)

	_, err = Project(context.Background(), nil, "MARKER_BAD_REL")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "MARKER_BAD_REL")
}

func TestValidateEdgeRecord_RefusesUnresolvedWithEvidence(t *testing.T) {
	ev := "public note"
	err := ValidateEdgeRecord(EdgeRecord{
		EdgeKind: EdgeCrossVersion,
		From:     ControlKey{Code: "fw-a", Version: "1.0", Citation: "A.1"},
		To:       EdgeTarget{Control: &ControlKey{Code: "fw-b", Version: "1.0", Citation: "B.1"}},
		Relation: "related",
		Source:   "invented",
		Resolved: false,
		Evidence: &ev,
	})
	require.Error(t, err)
}
