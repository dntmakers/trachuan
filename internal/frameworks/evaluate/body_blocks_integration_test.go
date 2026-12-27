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

type markedBody struct{ Format, Text string }

func withoutBodyFormats(t *testing.T, seen invariantObservation) (invariantObservation, []markedBody) {
	t.Helper()
	var bodies []markedBody
	if seen.Operation == "read" {
		var response struct {
			Items []struct {
				Units []struct {
					Kind   string `json:"kind"`
					Text   string `json:"text"`
					Format string `json:"format"`
				} `json:"units"`
			} `json:"items"`
		}
		require.NoError(t, json.Unmarshal(seen.Value, &response))
		counts := map[string]int{}
		for _, item := range response.Items {
			for _, unit := range item.Units {
				if unit.Kind == "body" {
					bodies = append(bodies, markedBody{unit.Format, unit.Text})
					if unit.Format != "" {
						counts[unit.Format]++
					}
				}
			}
		}
		value := string(seen.Value)
		for format, count := range counts {
			mark := `,"format":"` + format + `"`
			require.Equal(t, count, strings.Count(value, mark))
			value = strings.ReplaceAll(value, mark, "")
		}
		seen.Value = []byte(value)
	}
	for _, raw := range [][]byte{seen.Value, seen.Scores, seen.Evidence, seen.Text} {
		require.NotContains(t, string(raw), "body_blocks", seen.Operation)
		require.NotContains(t, string(raw), `"format"`, seen.Operation)
	}
	return seen, bodies
}

func stripFormats(t *testing.T, seen []invariantObservation) ([]invariantObservation, map[string][]markedBody) {
	t.Helper()
	require.NotEmpty(t, seen)
	stripped := make([]invariantObservation, len(seen))
	bodies := map[string][]markedBody{}
	for i := range seen {
		var found []markedBody
		stripped[i], found = withoutBodyFormats(t, seen[i])
		if len(found) > 0 {
			bodies[seen[i].Mode] = found
		}
	}
	return stripped, bodies
}

func TestBodyBlocks_MarkingChangesOnlyReadBodyUnits(t *testing.T) {
	ctx := context.Background()
	key := []byte(strings.Repeat("k", 32))
	conn, req := schemaThreeFixture(t)
	require.NoError(t, verifyRestored(ctx, conn, req))
	_, err := conn.Exec(ctx, `UPDATE control_text SET body=$1,notes='{Invented note}',tables='{A  B}'`, rowfixture.BlockBody)
	require.NoError(t, err)
	const free = "fw:fw-beta:1#A"
	licensed := []string{"fw:fw-alpha:1#A", "fw:fw-alpha:2#A", "fw:fw-gamma:1#A"}
	open := func(t *testing.T) Engine {
		t.Helper()
		engine, closeEngine, openErr := fixtureOpener(ctx, conn, key)
		require.NoError(t, openErr)
		t.Cleanup(closeEngine)
		return engine
	}
	responses := func(t *testing.T, who serve.Caller) []invariantObservation {
		t.Helper()
		seen, observeErr := observe(ctx, open(t), req, who)
		require.NoError(t, observeErr)
		return seen
	}
	markLicensed := func(t *testing.T, list string) {
		t.Helper()
		tag, markErr := conn.Exec(ctx, `UPDATE control_text t SET body_blocks=$1::text::jsonb FROM control c JOIN framework_version v ON v.id=c.version_id WHERE c.id=t.control_id AND v.access='licensed'`, list)
		require.NoError(t, markErr)
		require.EqualValues(t, len(licensed), tag.RowsAffected())
	}
	lines := func(format string) []markedBody {
		var units []markedBody
		for _, line := range strings.Split(rowfixture.BlockBody, "\n") {
			if line != "" {
				units = append(units, markedBody{format, line})
			}
		}
		return units
	}
	callers := []struct {
		name  string
		who   serve.Caller
		reads []string
	}{
		{"nothing", serve.Caller{Readable: func(string, string) bool { return false }}, nil},
		{"free", freeCaller(), []string{free}},
		{"full", fullCaller(), append([]string{free}, licensed...)},
	}
	bodiesOf := func(handles []string, units []markedBody) map[string][]markedBody {
		bodies := map[string][]markedBody{}
		for _, handle := range handles {
			bodies[handle] = units
		}
		return bodies
	}
	unmarked, marked := map[string][]invariantObservation{}, map[string][]invariantObservation{}
	for _, caller := range callers {
		t.Run("unmarked/"+caller.name, func(t *testing.T) {
			unmarked[caller.name] = responses(t, caller.who)
			_, bodies := stripFormats(t, unmarked[caller.name])
			require.Equal(t, bodiesOf(caller.reads, lines("")), bodies)
		})
	}
	_, err = conn.Exec(ctx, rowfixture.MarkBodies)
	require.NoError(t, err)
	for _, caller := range callers {
		t.Run("text/"+caller.name, func(t *testing.T) {
			marked[caller.name] = responses(t, caller.who)
			stripped, bodies := stripFormats(t, marked[caller.name])
			require.Equal(t, unmarked[caller.name], stripped)
			require.Equal(t, bodiesOf(caller.reads, lines("text")), bodies)
		})
	}
	markLicensed(t, rowfixture.BlockList)
	for _, caller := range callers {
		t.Run("every format/"+caller.name, func(t *testing.T) {
			seen := responses(t, caller.who)
			_, bodies := stripFormats(t, seen)
			if caller.name != "full" {
				require.Equal(t, marked[caller.name], seen)
				return
			}
			want := bodiesOf(licensed, []markedBody{
				{"label", "Audit:"}, {"text", "Run it."}, {"literal", "$ one \\\n  two \\\n\n$ three"}, {"table", "A  B\n1  2"}, {"table", "A  B\n3  4"},
			})
			want[free] = lines("text")
			require.Equal(t, want, bodies)
			require.Len(t, seen, len(marked[caller.name]))
			for i, before := range marked[caller.name] {
				if before.Operation != "read" || before.Mode == free {
					require.Equal(t, before, seen[i])
				}
			}
		})
	}
	markLicensed(t, rowfixture.BadBlockLists()["gap"])
	for _, caller := range callers[:2] {
		t.Run("bad list/"+caller.name, func(t *testing.T) {
			require.Equal(t, marked[caller.name], responses(t, caller.who))
		})
	}
	t.Run("bad list/full", func(t *testing.T) {
		response, readErr := open(t).Read(ctx, serve.ReadRequest{Items: []serve.ReadItem{{Handle: licensed[0]}, {Handle: free}}}, fullCaller())
		require.NoError(t, readErr)
		require.Len(t, response.Items, 2)
		require.Equal(t, "text_unavailable", response.Items[0].Error)
		require.Len(t, response.Items[0].Units, 1)
		require.Equal(t, "head", response.Items[0].Units[0].Kind)
		require.Empty(t, response.Items[1].Error)
		require.True(t, response.Items[1].Complete)
	})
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
