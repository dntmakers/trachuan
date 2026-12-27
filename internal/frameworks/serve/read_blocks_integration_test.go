//go:build integration

package serve

import (
	"context"
	"encoding/json"
	"net"
	"sync/atomic"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	testframeworks "danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

const (
	markedControl = "fw:fw-alpha:2#A-2"
	otherControl  = "fw:fw-alpha:2#A-3"
)

func setSecondText(t *testing.T, e *Engine, assignment string, args ...any) {
	t.Helper()
	tag, err := e.db.Exec(context.Background(), `UPDATE control_text SET `+assignment+` WHERE control_id=(SELECT c.id FROM control c JOIN framework_version v ON v.id=c.version_id
 WHERE v.framework_code='fw-alpha' AND v.version='2' AND c.citation='A-2')`, args...)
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
	setSecondText(t, three, `body_blocks=$1::text::jsonb`, rowfixture.BlockList)
	good := read(three, full)
	require.Equal(t, wantFull, raw(good))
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

type countingConn struct {
	net.Conn
	received *atomic.Int64
}

func (c countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.received.Add(int64(n))
	return n, err
}

func TestRead_BoundsTheBlockListBeforeItLeavesTheDatabase(t *testing.T) {
	ctx := context.Background()
	built, trace := buildFixture(t, false)
	three := openSchema(t, built, 3)
	received := &atomic.Int64{}
	cfg := three.db.Config()
	dial := cfg.ConnConfig.DialFunc
	cfg.ConnConfig.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		return countingConn{conn, received}, err
	}
	counted, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(counted.Close)
	three.db = counted
	request := ReadRequest{Items: []ReadItem{{Handle: markedControl}, {Handle: otherControl}}}
	setSecondText(t, three, `body=rtrim(repeat(E'a\n',16384),E'\n'),
 body_blocks=(SELECT jsonb_agg(jsonb_build_object('format','literal','first',i,'last',i) ORDER BY i) FROM generate_series(0,16383) i)`)
	most, err := three.Read(ctx, ReadRequest{Items: request.Items[:1]}, fakeCaller("*"))
	require.NoError(t, err)
	require.Empty(t, most.Items[0].Error)
	require.NotEmpty(t, most.Items[0].Next)
	setSecondText(t, three, `body='a',body_blocks=jsonb_build_array(repeat('a',8*1024*1024))`)
	received.Store(0)
	trace.reset()
	got, err := three.Read(ctx, request, fakeCaller("*"))
	require.NoError(t, err)
	require.Less(t, received.Load(), int64(1<<20))
	trace.assertProjection(t, three.project(fakeCaller("*")).readable)
	require.Equal(t, textUnavailable, got.Items[0].Error)
	require.Len(t, got.Items[0].Units, 1)
	require.Equal(t, "head", got.Items[0].Units[0].Kind)
	require.Empty(t, got.Items[1].Error)
	require.True(t, got.Items[1].Complete)
}
