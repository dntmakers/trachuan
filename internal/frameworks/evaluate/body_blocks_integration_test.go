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

func TestBodyBlocks_ChangeNoResponse(t *testing.T) {
	ctx := context.Background()
	key := []byte(strings.Repeat("k", 32))
	conn, req := schemaThreeFixture(t)
	require.NoError(t, verifyRestored(ctx, conn, req))
	responses := func(caller string) []invariantObservation {
		engine, closeEngine, err := fixtureOpener(ctx, conn, key)
		require.NoError(t, err)
		defer closeEngine()
		who := freeCaller()
		if caller == "full" {
			who = fullCaller()
		}
		seen, err := observe(ctx, engine, req, who)
		require.NoError(t, err)
		return seen
	}
	free, full := responses("free"), responses("full")
	_, err := conn.Exec(ctx, rowfixture.MarkBodies)
	require.NoError(t, err)
	require.Equal(t, free, responses("free"))
	require.Equal(t, full, responses("full"))
	require.NotEmpty(t, full)
	for _, response := range full {
		require.NotContains(t, string(response.Value)+string(response.Text)+string(response.Evidence), "body_blocks")
		require.NotContains(t, string(response.Value), `"format"`)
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

func TestBadBlockList_ChangesNoReducedResponse(t *testing.T) {
	ctx := context.Background()
	key := []byte(strings.Repeat("k", 32))
	conn, req := schemaThreeFixture(t)
	_, err := conn.Exec(ctx, rowfixture.MarkBodies)
	require.NoError(t, err)
	seen := func(run func(Engine) error) error {
		engine, closeEngine, openErr := fixtureOpener(ctx, conn, key)
		require.NoError(t, openErr)
		defer closeEngine()
		return run(engine)
	}
	var before, after []invariantObservation
	require.NoError(t, seen(func(e Engine) (err error) { before, err = observe(ctx, e, req, freeCaller()); return err }))
	tag, err := conn.Exec(ctx, `UPDATE control_text t SET body_blocks='[]' FROM control c JOIN framework_version v ON v.id=c.version_id WHERE c.id=t.control_id AND v.access='licensed' AND t.body<>''`)
	require.NoError(t, err)
	require.Positive(t, tag.RowsAffected())
	require.NoError(t, seen(func(e Engine) (err error) { after, err = observe(ctx, e, req, freeCaller()); return err }))
	require.Equal(t, before, after)
	require.Empty(t, comparisonFailures(before, after))
	var failed *caseFailure
	require.ErrorAs(t, seen(func(e Engine) error { _, fullErr := observe(ctx, e, req, fullCaller()); return fullErr }), &failed)
	require.Equal(t, "invariant read item failed", failed.operation)
}
