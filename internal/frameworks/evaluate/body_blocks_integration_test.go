//go:build integration

package evaluate

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func schemaThreeFixture(t *testing.T) (*pgx.Conn, EvaluationRequest) {
	t.Helper()
	conn, req := evaluationFixture(t)
	snapshot, parsed := rowfixture.SchemaThreeSteps(parse.Default())
	_, err := conn.Exec(t.Context(), rowfixture.SchemaThree)
	require.NoError(t, err)
	_, err = conn.Exec(t.Context(), `UPDATE release SET snapshot_recipe=$1,parse_recipe=$2`, snapshot, parsed)
	require.NoError(t, err)
	for name, step := range map[string]any{"snapshot": snapshot, "parse": parsed} {
		req.StepRecipes[name], err = json.Marshal(step)
		require.NoError(t, err)
		req.RecipeHashes[name] = build.RecipeSHA256(step)
	}
	return conn, req
}

func withoutBodyFormats(t *testing.T, raw []byte) ([]byte, int) {
	t.Helper()
	const mark = `,"format":"text"`
	var response struct {
		Items []struct {
			Units []struct {
				Kind   string `json:"kind"`
				Format string `json:"format"`
			} `json:"units"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(raw, &response))
	bodies := 0
	for _, item := range response.Items {
		for _, unit := range item.Units {
			if unit.Kind == "body" {
				bodies++
				require.Equal(t, "text", unit.Format)
			} else {
				require.Empty(t, unit.Format, unit.Kind)
			}
		}
	}
	require.Equal(t, bodies, strings.Count(string(raw), mark))
	return []byte(strings.ReplaceAll(string(raw), mark, "")), bodies
}

func TestBodyBlocks_MarkingChangesOnlyReadBodyUnits(t *testing.T) {
	ctx := context.Background()
	key := []byte(strings.Repeat("k", 32))
	conn, req := schemaThreeFixture(t)
	require.NoError(t, verifyRestored(ctx, conn, req))
	_, err := conn.Exec(ctx, `UPDATE control_text SET body=$1,notes='{Invented note}',tables='{A  B}'`, "Invented first line.\n\n  Invented second line.\nInvented third line.")
	require.NoError(t, err)
	responses := func(who serve.Caller) []invariantObservation {
		engine, closeEngine, openErr := fixtureOpener(ctx, conn, key)
		require.NoError(t, openErr)
		defer closeEngine()
		seen, observeErr := observe(ctx, engine, req, who)
		require.NoError(t, observeErr)
		return seen
	}
	callers := []struct {
		name  string
		who   serve.Caller
		reads bool
	}{
		{"nothing", serve.Caller{Readable: func(string, string) bool { return false }}, false},
		{"free", freeCaller(), true},
		{"full", fullCaller(), true},
	}
	before := map[string][]invariantObservation{}
	for _, caller := range callers {
		before[caller.name] = responses(caller.who)
	}
	_, err = conn.Exec(ctx, rowfixture.MarkBodies)
	require.NoError(t, err)
	for _, caller := range callers {
		t.Run(caller.name, func(t *testing.T) {
			after := responses(caller.who)
			require.NotEmpty(t, after)
			if !caller.reads {
				require.Equal(t, before[caller.name], after)
				return
			}
			marked := 0
			for i := range after {
				require.NotContains(t, string(after[i].Value), "body_blocks")
				if after[i].Operation == "read" {
					value, bodies := withoutBodyFormats(t, after[i].Value)
					after[i].Value = value
					marked += bodies
				}
			}
			require.Equal(t, before[caller.name], after)
			require.Positive(t, marked)
		})
	}
}

func TestMutation_ChangesBodyBlocksWithBody(t *testing.T) {
	ctx := context.Background()
	key := []byte(strings.Repeat("k", 32))
	conn, req := schemaThreeFixture(t)
	_, err := conn.Exec(ctx, rowfixture.MarkBodies)
	require.NoError(t, err)
	base, closeBase, err := fixtureOpener(ctx, conn, key)
	require.NoError(t, err)
	before, err := observe(ctx, base, req, freeCaller())
	require.NoError(t, err)
	closeBase()
	blocks := func(access string) []string {
		var values []string
		require.NoError(t, conn.QueryRow(ctx, `SELECT array_agg(t.body_blocks::text ORDER BY c.id) FROM control_text t JOIN control c ON c.id=t.control_id JOIN framework_version v ON v.id=c.version_id WHERE v.access=$1`, access).Scan(&values))
		return values
	}
	licensed, open := blocks("licensed"), blocks("free")
	require.NoError(t, mutateClass(ctx, conn, freeCaller(), "control_text"))
	changed := blocks("licensed")
	require.Len(t, changed, len(licensed))
	for i := range changed {
		require.NotEqual(t, licensed[i], changed[i])
		decoded, decodeErr := parse.DecodeTextBlocks([]byte(changed[i]), "Invariant replacement body")
		require.NoError(t, decodeErr)
		require.NotEmpty(t, decoded)
	}
	require.Equal(t, open, blocks("free"))
	after, closeAfter, err := fixtureOpener(ctx, conn, key)
	require.NoError(t, err)
	defer closeAfter()
	got, err := observe(ctx, after, req, freeCaller())
	require.NoError(t, err)
	require.Empty(t, comparisonFailures(before, got))
}
