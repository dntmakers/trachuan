package build

import (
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
	sqlStatement     = regexp.MustCompile(`\b(SELECT|COMMENT|CREATE|DROP|ALTER)\b`)
	sqlQuoted        = regexp.MustCompile(`'(?:[^']|'')*'`)
	sqlOperator      = regexp.MustCompile(`OPERATOR\(pg_catalog\.[^)\s]+\)`)
	sqlCall          = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)?)\s*\(`)
	sqlRelation      = regexp.MustCompile(`(?i)\b(?:FROM|JOIN)\s+([A-Za-z_][A-Za-z0-9_.]*)`)
	sqlCast          = regexp.MustCompile(`::\s*([A-Za-z_][A-Za-z0-9_.]*)`)
	sqlCatalogName   = regexp.MustCompile(`(^|[^.A-Za-z0-9_])(pg_[a-z0-9_]+)\b`)
	sqlBareOperator  = regexp.MustCompile(`[=<>!~]`)
	sqlCallKeywords  = map[string]bool{"EXISTS": true, "IN": true, "OPERATOR": true, "WITH": true, "VALUES": true, "AS": true, "ANY": true, "ALL": true, "NOT": true, "AND": true, "OR": true, "SELECT": true, "WHERE": true, "ON": true}
	catalogQualified = "pg_catalog."
)

func unqualifiedCatalogUse(statement string) []string {
	text := sqlOperator.ReplaceAllString(sqlQuoted.ReplaceAllString(statement, "''"), " ")
	var found []string
	for _, match := range sqlCall.FindAllStringSubmatch(text, -1) {
		name := match[1]
		if strings.Contains(name, ".") && !strings.HasPrefix(name, catalogQualified) || !strings.Contains(name, ".") && !sqlCallKeywords[strings.ToUpper(name)] {
			found = append(found, "call "+name)
		}
	}
	for _, pattern := range []*regexp.Regexp{sqlRelation, sqlCast} {
		for _, match := range pattern.FindAllStringSubmatch(text, -1) {
			if !strings.HasPrefix(match[1], catalogQualified) {
				found = append(found, "name "+match[1])
			}
		}
	}
	for _, match := range sqlCatalogName.FindAllStringSubmatch(text, -1) {
		if match[2] != "pg_catalog" {
			found = append(found, "catalog "+match[2])
		}
	}
	if sqlBareOperator.MatchString(text) {
		found = append(found, "operator")
	}
	return found
}

func TestCatalogCheck_FindsUnqualifiedUse(t *testing.T) {
	for _, statement := range []string{
		`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname OPERATOR(pg_catalog.=) $1)`,
		`SELECT current_database()`,
		`SELECT $1::text`,
		`SELECT 1 FROM pg_catalog.pg_database d, pg_roles r`,
		`SELECT 1 FROM pg_catalog.pg_database d WHERE d.datname=$1`,
		`SELECT public.f()`,
		`SELECT 1 FROM pg_catalog.pg_database d JOIN other o ON true`,
	} {
		require.NotEmpty(t, unqualifiedCatalogUse(statement), statement)
	}
	require.Empty(t, unqualifiedCatalogUse(`SELECT pg_catalog.shobj_description(d.oid, 'pg_database') FROM pg_catalog.pg_database d WHERE d.datname OPERATOR(pg_catalog.=) $1 AND EXISTS(SELECT 1)`))
}

func TestOfflineRestore_QualifiesCatalogReferences(t *testing.T) {
	files := []string{"offline_restore.go"}
	proof, err := filepath.Glob(filepath.Join("..", "..", "proofdb", "*.go"))
	require.NoError(t, err)
	for _, name := range proof {
		if !strings.HasSuffix(name, "_test.go") {
			files = append(files, name)
		}
	}
	require.Greater(t, len(files), 4)
	statements := 0
	for _, name := range files {
		parsed, parseErr := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		require.NoError(t, parseErr)
		ast.Inspect(parsed, func(node ast.Node) bool {
			lit, ok := node.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, unquoteErr := strconv.Unquote(lit.Value)
			require.NoError(t, unquoteErr)
			if !sqlStatement.MatchString(value) {
				return true
			}
			statements++
			require.Empty(t, unqualifiedCatalogUse(value), "%s: %s", name, value)
			return true
		})
	}
	require.Greater(t, statements, 6)
}
