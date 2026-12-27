//go:build integration && frameworksproof

package proof

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const formerBenchmark = "cisbenchgcpfoundation-v5-0-1-pdf"

func formerParseRecipe(t *testing.T, ids ...string) string {
	t.Helper()
	identity := ""
	bindings := []steprecipe.Binding{}
	for _, id := range ids {
		entry, ok := parse.Default().Requirements(id)
		require.True(t, ok)
		bindings = append(bindings, steprecipe.BindingFor(id, entry))
		if id == formerBenchmark {
			identity = strings.Repeat("a", 64)
		}
	}
	raw, err := json.Marshal(steprecipe.NewParseRecipe(bindings, identity))
	require.NoError(t, err)
	return string(raw)
}

func formerFixture(t *testing.T) *pgx.Conn {
	t.Helper()
	conn := poolFixture(t)
	entry, ok := parse.Default().Requirements(formerBenchmark)
	require.True(t, ok)
	//nolint:misspell // Match the schema column.
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE framework SET aliases=ARRAY['Second','First']`, nil},
		{`INSERT INTO framework VALUES (2,$1,'Invented','Invented','{}')`, []any{entry.EditionCode}},
		{`INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES (2,$1,$2,'en','licensed','invented','-infinity',1)`, []any{entry.EditionCode, entry.EditionVersion}},
		{`INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES (3,'alpha','2','en','licensed','invented','2099-01-01',2)`, nil},
		{`INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES (3,3,1,'a 1','A1','control','Three','active')`, nil},
		{testfixture.UpdateRecipes, testfixture.RecipeFixture(t, "parse", steprecipe.ParseVersion).Columns()},
		{`UPDATE release SET parse_recipe=$1::text::jsonb,framework_count=2,version_count=3,control_count=3,versions_sealed=true`, []any{formerParseRecipe(t, formerBenchmark, "nist-oscal-800-53")}},
	} {
		_, err := conn.Exec(t.Context(), statement.sql, statement.args...)
		require.NoError(t, err)
	}
	return conn
}

func TestReadFormerPool_ReadsTheRestoredIdentity(t *testing.T) {
	conn := formerFixture(t)
	entry, _ := parse.Default().Requirements(formerBenchmark)
	pool, err := ReadFormerPool(t.Context(), conn, parse.Default(), "20990101")
	require.NoError(t, err)
	want := FormerPoolIdentity{Release: "20990101", Versions: []FormerVersionIdentity{
		{Code: "alpha", Version: "1", Handle: "fw:alpha:1", Access: "free", Released: strPtr("2099-01-01"), Ordinal: 1, Aliases: []string{"Second", "First"},
			Controls: []FormerControlIdentity{{Handle: "fw:alpha:1#A", Norm: "A"}, {Handle: "fw:alpha:1#B", Norm: "B"}}},
		{Code: "alpha", Version: "2", Handle: "fw:alpha:2", Access: "licensed", Released: strPtr("2099-01-01"), Ordinal: 2, Aliases: []string{"Second", "First"},
			Controls: []FormerControlIdentity{{Handle: "fw:alpha:2#a%201", Norm: "A1"}}},
		{Code: entry.EditionCode, Version: entry.EditionVersion, Handle: "fw:" + entry.EditionCode + ":" + entry.EditionVersion, Access: "licensed", Ordinal: 1,
			Aliases: []string{}, CISBenchmark: true, Controls: []FormerControlIdentity{}},
	}}
	require.Equal(t, want, pool)
	_, err = formerVerifyPool(pool, []string{"fw:alpha:1"}, []string{"fw:alpha:2", want.Versions[2].Handle})
	require.NoError(t, err)
}

func TestReadFormerPool_RefusesUnusableMetadata(t *testing.T) {
	for name, tc := range map[string]struct {
		statement string
		cause     error
		code      string
	}{
		"open end date":            {`UPDATE framework_version SET released='infinity' WHERE id=3`, errFormerPool, CodeBinding},
		"date before the era":      {`UPDATE framework_version SET released='0044-01-01 BC' WHERE id=3`, errFormerPool, CodeBinding},
		"date beyond four digits":  {`UPDATE framework_version SET released='10000-01-01' WHERE id=3`, errFormerPool, CodeBinding},
		"benchmark not bound":      {`UPDATE release SET parse_recipe='` + formerParseRecipe(t, "nist-oscal-800-53") + `'`, errFormerPool, CodeBinding},
		"bound benchmark missing":  {`DELETE FROM framework_version WHERE id=2; UPDATE release SET version_count=2`, errFormerPool, CodeBinding},
		"unknown parser":           {`UPDATE release SET parse_recipe='{"parameters":{"parsers":[{"id":"invented"}]}}'`, releaserow.ErrSteps, CodeBinding},
		"parse recipe wrong shape": {`UPDATE release SET parse_recipe='{"parameters":[]}'`, releaserow.ErrSteps, CodeBinding},
		"unread recipe field":      {`UPDATE release SET parse_recipe=jsonb_set(parse_recipe,'{parameters,invented}','1')`, releaserow.ErrSteps, CodeBinding},
		"another step recipe":      {`UPDATE release SET chunk_recipe='{}'`, releaserow.ErrSteps, CodeBinding},
		"another count":            {`UPDATE release SET control_count=2`, releaserow.ErrIdentity, CodeBinding},
		"another release":          {`UPDATE release SET rel='20990102'`, errFormerPool, CodeBinding},
		"missing table":            {`ALTER TABLE control RENAME TO invented_control`, nil, CodeRestore},
	} {
		t.Run(name, func(t *testing.T) {
			conn := formerFixture(t)
			_, err := conn.Exec(t.Context(), `ALTER TABLE framework_version DISABLE TRIGGER USER; `+tc.statement)
			require.NoError(t, err)
			pool, err := ReadFormerPool(t.Context(), conn, parse.Default(), "20990101")
			require.Equal(t, tc.code, Code(err))
			if tc.cause != nil {
				require.ErrorIs(t, err, tc.cause)
			}
			require.Zero(t, pool)
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	conn := formerFixture(t)
	_, err := ReadFormerPool(ctx, conn, parse.Default(), "20990101")
	require.Equal(t, CodeCancelled, Code(err))
}

func TestStoredReaders_RefuseAnotherPair(t *testing.T) {
	raw, err := json.Marshal(readerPair(t))
	require.NoError(t, err)
	conn := formerFixture(t)
	_, err = ReadPoolSnapshot(t.Context(), conn, parse.Default())
	require.NoError(t, err)
	_, err = conn.Exec(t.Context(), `UPDATE release SET dense_recipe=$1::text::jsonb`, string(raw))
	require.NoError(t, err)
	_, err = ReadPoolSnapshot(t.Context(), conn, parse.Default())
	require.Equal(t, CodeBinding, Code(err))
	_, err = ReadPoolRow(t.Context(), conn, parse.Default(), ReplayRelease{}, poolRuntime)
	require.Equal(t, CodeBinding, Code(err))
	_, err = ReadFormerPool(t.Context(), conn, parse.Default(), "20990101")
	require.Equal(t, CodeBinding, Code(err))
	require.Equal(t, CodeBinding, Code(CheckRestoredRelease(t.Context(), conn, parse.Default(), ReleaseBinding{Rel: "20990101"})))
}
