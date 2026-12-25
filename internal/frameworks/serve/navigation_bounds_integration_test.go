//go:build integration

package serve

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"github.com/stretchr/testify/require"
)

const boundsVersionSQL = `(SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='2')`

func reopenFixture(t *testing.T, e *Engine) (*Engine, error) {
	t.Helper()
	return Open(context.Background(), e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
}

func requireRefused(t *testing.T, e *Engine) {
	t.Helper()
	refused, err := reopenFixture(t, e)
	require.Nil(t, refused)
	require.Equal(t, ErrUnavailable, err)
	require.EqualError(t, err, "unavailable")
}

func encodedOutline(t *testing.T, e *Engine) int {
	t.Helper()
	response, err := e.Outline(OutlineRequest{Handle: "fw:fw-alpha:2"}, Caller{AccessUnavailable: true})
	require.NoError(t, err)
	raw, err := json.Marshal(response)
	require.NoError(t, err)
	return len(raw)
}

func TestOpen_BoundsTheEncodedOutline(t *testing.T) {
	e, _ := buildFixture(t, false)
	ctx := context.Background()
	const added, titleSize = 800, 2400
	_, err := e.db.Exec(ctx, `INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status)
 SELECT 1000+n,`+boundsVersionSQL+`,1000+n,'X-'||n,'X-'||n,'control',repeat('x',$1),'' FROM generate_series(1,$2::int) n`, titleSize, added)
	require.NoError(t, err)
	opened, err := reopenFixture(t, e)
	require.NoError(t, err)
	missing := OutlineBytesMax - encodedOutline(t, opened)
	require.Positive(t, missing)
	_, err = e.db.Exec(ctx, `UPDATE control SET title=title||repeat('x',$1::int+CASE WHEN id=1001 THEN $2::int ELSE 0 END) WHERE id>1000`, missing/added, missing%added)
	require.NoError(t, err)
	opened, err = reopenFixture(t, e)
	require.NoError(t, err)
	require.Equal(t, OutlineBytesMax, encodedOutline(t, opened))
	_, err = e.db.Exec(ctx, `UPDATE control SET title=title||'x' WHERE id=1002`)
	require.NoError(t, err)
	requireRefused(t, e)
}

func TestOpen_BoundsServedTitles(t *testing.T) {
	e, _ := buildFixture(t, false)
	ctx := context.Background()
	setTitles := func(title string) {
		_, err := e.db.Exec(ctx, `UPDATE control SET title=$1 WHERE version_id=`+boundsVersionSQL, title)
		require.NoError(t, err)
	}
	for _, title := range []string{strings.Repeat("ế", servedTitleMax), strings.Repeat("<", servedTitleMax/6)} {
		setTitles(title)
		opened, err := reopenFixture(t, e)
		require.NoError(t, err)
		for _, caller := range []Caller{fakeCaller(), fakeCaller("*")} {
			head := navigationHead(t, opened, caller, "fw:fw-alpha:2#A-1")
			require.Equal(t, []string{title, title, title}, []string{head.Title, head.Previous.Title, head.Following.Title})
		}
		setTitles(title + "x")
		requireRefused(t, e)
	}
}

func TestOpen_RefusesAnInfiniteReleaseDate(t *testing.T) {
	e, _ := buildFixture(t, false)
	for _, tc := range []struct {
		released string
		refused  bool
	}{{"-infinity", false}, {"infinity", true}} {
		require.NoError(t, execPoolFixture(context.Background(), e, `ALTER TABLE framework_version DISABLE TRIGGER framework_version_immutable;
 UPDATE framework_version SET released='`+tc.released+`' WHERE framework_code='fw-alpha' AND version='1';
 ALTER TABLE framework_version ENABLE TRIGGER framework_version_immutable`))
		if tc.refused {
			requireRefused(t, e)
			continue
		}
		_, err := reopenFixture(t, e)
		require.NoError(t, err)
	}
}
