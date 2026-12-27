//go:build integration

package serve

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	testframeworks "danny.vn/trachuan/internal/frameworks/testfixture"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

const (
	markedControl = "fw:fw-alpha:2#A-2"
	otherControl  = "fw:fw-alpha:2#A-3"
)

func setSecondText(t *testing.T, e *Engine, assignment string, args ...any) {
	t.Helper()
	setText(t, e, "A-2", assignment, args...)
}

func setText(t *testing.T, e *Engine, citation, assignment string, args ...any) {
	t.Helper()
	tag, err := e.db.Exec(context.Background(), `UPDATE control_text SET `+assignment+` WHERE control_id=(SELECT c.id FROM control c JOIN framework_version v ON v.id=c.version_id
 WHERE v.framework_code='fw-alpha' AND v.version='2' AND c.citation='`+citation+`')`, args...)
	require.NoError(t, err)
	require.EqualValues(t, 1, tag.RowsAffected())
}

func openSchema(t *testing.T, e *Engine, version int) *Engine {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, rowfixture.UseSchema(ctx, e.db, version))
	snapshot, parsed := testframeworks.Recipes(parse.Default())
	steps := []any{snapshot, parsed}
	if version == 3 {
		marked, markedParse := rowfixture.SchemaThreeSteps(parse.Default())
		steps = []any{marked, markedParse}
	}
	_, err := e.db.Exec(ctx, `UPDATE release SET snapshot_recipe=$1,parse_recipe=$2`, steps...)
	require.NoError(t, err)
	opened, err := Open(ctx, e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
	require.NoError(t, err)
	return opened
}

func bodyOf(units []ReadUnit) []ReadUnit {
	var body []ReadUnit
	for _, unit := range units {
		if unit.Kind == "body" {
			body = append(body, unit)
		}
	}
	return body
}

func TestRead_BlocksOnlyChangeTheBodyUnits(t *testing.T) {
	ctx := context.Background()
	full := fakeCaller("*")
	built, _ := buildFixture(t, false)
	engine := openSchema(t, built, 2)
	setSecondText(t, engine, `body=$1,notes='{Invented note}',tables='{A  B}'`, rowfixture.BlockBody)
	read := func(e *Engine, item ReadItem) ReadItemResult {
		t.Helper()
		response, err := e.Read(ctx, ReadRequest{Items: []ReadItem{item}}, full)
		require.NoError(t, err)
		require.Len(t, response.Items, 1)
		return response.Items[0]
	}
	before := read(engine, ReadItem{Handle: markedControl})
	require.True(t, before.Complete)
	lines := []ReadUnit{
		bodyUnit("", "Audit:"), bodyUnit("", "Run it."), bodyUnit("", "$ one \\"), bodyUnit("", "  two \\"), bodyUnit("", "$ three"),
		bodyUnit("", "A  B"), bodyUnit("", "1  2"), bodyUnit("", "A  B"), bodyUnit("", "3  4"),
	}
	require.Equal(t, lines, bodyOf(before.Units))
	next := func(release string) string {
		return engine.encodeContinuation(continuation{Operation: "read", Release: release, Access: engine.project(full).version, Handle: markedControl, Mode: "control", Digest: digestValue([]string{"read-parts/2", markedControl, "control"}), Unit: 5})
	}
	continued := read(engine, ReadItem{Next: next(engine.release)})
	require.True(t, continued.Complete)
	require.Equal(t, before.Units[5:], continued.Units)

	engine = openSchema(t, engine, 3)
	require.Equal(t, before, read(engine, ReadItem{Handle: markedControl}))
	setSecondText(t, engine, `body_blocks=$1::text::jsonb`, rowfixture.BlockList)
	after := read(engine, ReadItem{Handle: markedControl})
	require.True(t, after.Complete)
	marked := []ReadUnit{
		bodyUnit("label", "Audit:"), bodyUnit("text", "Run it."), bodyUnit("literal", "$ one \\\n  two \\\n\n$ three"),
		bodyUnit("table", "A  B\n1  2"), bodyUnit("table", "A  B\n3  4"),
	}
	require.Equal(t, marked, bodyOf(after.Units))
	require.Equal(t, before.Units[:2], after.Units[:2])
	require.Equal(t, before.Units[2+len(lines):], after.Units[2+len(marked):])
	require.Equal(t, "release_expired", read(engine, ReadItem{Next: next("20981231")}).Error)

	setSecondText(t, engine, `body='',body_blocks='[]'::jsonb`)
	require.Empty(t, bodyOf(read(engine, ReadItem{Handle: markedControl}).Units))
}

func TestRead_LongLiteralSurvivesTheCallCap(t *testing.T) {
	ctx := context.Background()
	full := fakeCaller("*")
	engine, _ := buildFixture(t, false)
	literals := map[string]string{}
	for handle, command := range map[string]string{markedControl: "$ invented", otherControl: "# another"} {
		literal := strings.TrimSuffix(strings.Repeat(command+" \\\n    --flag \"x\"\n\n", 2500), "\n\n")
		blocks, err := json.Marshal([]parse.TextBlock{{Format: "label"}, {Format: "literal", First: 1, Last: 1 + strings.Count(literal, "\n")}})
		require.NoError(t, err)
		_, citation, _ := strings.Cut(handle, "#")
		setText(t, engine, citation, `body=$1,body_blocks=$2::text::jsonb`, "Audit:\n"+literal, string(blocks))
		literals[handle] = literal
	}
	items := []ReadItem{{Handle: markedControl}, {Handle: otherControl}}
	joined, last, total := map[string]string{}, map[string]int{}, map[string]int{}
	labels, finished := map[string]int{}, map[string]bool{}
	pages, deferred := 0, 0
	for len(items) > 0 {
		response, err := engine.Read(ctx, ReadRequest{Items: items}, full)
		require.NoError(t, err)
		require.Len(t, response.Items, len(items))
		pages++
		require.Less(t, pages, 20)
		items = nil
		used := 0
		for _, item := range response.Items {
			require.Empty(t, item.Error)
			require.Equal(t, item.Next == "", item.Complete)
			require.False(t, finished[item.Handle])
			finished[item.Handle] = item.Complete
			if item.NotRead != "" {
				require.Equal(t, "call_cap", item.NotRead)
				require.Empty(t, item.Units)
				deferred++
			} else {
				require.NotEmpty(t, item.Units)
			}
			if item.Next != "" {
				items = append(items, ReadItem{Next: item.Next})
			}
			for _, unit := range item.Units {
				used += serializedSize(unit)
				require.LessOrEqual(t, serializedSize(unit), retrieval.PartSize)
				if unit.Part == 0 {
					if unit.Format == "label" {
						labels[item.Handle]++
					}
					continue
				}
				require.Equal(t, "literal", unit.Format)
				require.Equal(t, last[item.Handle]+1, unit.Part)
				if unit.Part > 1 {
					require.Equal(t, total[item.Handle], unit.Parts)
				}
				last[item.Handle], total[item.Handle] = unit.Part, unit.Parts
				joined[item.Handle] += unit.Text
			}
		}
		require.LessOrEqual(t, used, retrieval.ReadCallCap)
	}
	require.Greater(t, pages, 2)
	require.Positive(t, deferred)
	require.Equal(t, map[string]bool{markedControl: true, otherControl: true}, finished)
	require.Equal(t, map[string]int{markedControl: 1, otherControl: 1}, labels)
	require.Equal(t, literals, joined)
	require.Equal(t, total, last)
}

func TestRead_BadBlockListEndsOnlyItsItem(t *testing.T) {
	ctx := context.Background()
	full, reduced := fakeCaller("*"), fakeCaller()
	built, trace := buildFixture(t, false)
	two := openSchema(t, built, 2)
	setSecondText(t, two, `body=$1`, rowfixture.BlockBody)
	request := ReadRequest{Items: []ReadItem{{Handle: markedControl}, {Handle: otherControl}}}
	read := func(e *Engine, caller Caller) ReadResponse {
		t.Helper()
		trace.reset()
		response, err := e.Read(ctx, request, caller)
		require.NoError(t, err)
		require.Len(t, response.Items, 2)
		trace.assertProjection(t, e.project(caller).readable)
		return response
	}
	raw := func(response ReadResponse) string {
		data, err := json.Marshal(response)
		require.NoError(t, err)
		return string(data)
	}
	first, err := two.Read(ctx, ReadRequest{Items: request.Items[:1]}, full)
	require.NoError(t, err)
	wantFull, wantReduced := raw(read(two, full)), raw(read(two, reduced))
	three := openSchema(t, built, 3)
	require.Equal(t, wantFull, raw(read(three, full)))
	require.Equal(t, wantReduced, raw(read(three, reduced)))
	setSecondText(t, three, `body_blocks=$1::text::jsonb`, rowfixture.BlockList)
	good := read(three, full)
	require.NotEqual(t, wantFull, raw(good))
	require.Contains(t, raw(good), `"format":"literal"`)
	require.Equal(t, wantReduced, raw(read(three, reduced)))
	next := three.encodeContinuation(continuation{Operation: "read", Release: three.release, Access: three.project(full).version, Handle: markedControl, Mode: "control", Digest: readDigest(markedControl, "control"), Unit: 1})
	for reason, list := range rowfixture.BadBlockLists() {
		t.Run(reason, func(t *testing.T) {
			setSecondText(t, three, `body_blocks=$1::text::jsonb`, list)
			got := read(three, full)
			require.Equal(t, ReadItemResult{Handle: markedControl, Units: first.Items[0].Units[:1], Error: "text_unavailable"}, got.Items[0])
			require.Equal(t, good.Items[1], got.Items[1])
			require.True(t, got.Items[1].Complete)
			require.Equal(t, wantReduced, raw(read(three, reduced)))
			continued, readErr := three.Read(ctx, ReadRequest{Items: []ReadItem{{Next: next}}}, full)
			require.NoError(t, readErr)
			require.Equal(t, []ReadItemResult{{Handle: markedControl, Error: "text_unavailable"}}, continued.Items)
		})
	}
	hits, err := three.Search(ctx, Request{Query: "Invented quartz second safeguard", Limit: 5}, full)
	require.NoError(t, err)
	require.NotEmpty(t, hits.Hits)
}
