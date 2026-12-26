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

type navigationFields struct {
	Name, Publisher, Released string
	Position                  int
}

func navigationStatus(t *testing.T, e *Engine, caller Caller) map[string]navigationFields {
	t.Helper()
	status, err := e.CorpusStatus(context.Background(), StatusRequest{}, caller)
	require.NoError(t, err)
	fields := map[string]navigationFields{}
	for handle, v := range status.Versions {
		fields[handle] = navigationFields{v.Name, v.Publisher, v.Released, v.Position}
	}
	return fields
}

func navigationHead(t *testing.T, e *Engine, caller Caller, handle string) ReadHead {
	t.Helper()
	response, err := e.Read(context.Background(), ReadRequest{Items: []ReadItem{{Handle: handle}}}, caller)
	require.NoError(t, err)
	require.Empty(t, response.Items[0].Error)
	return *response.Items[0].Units[0].Head
}

func outlineByLevel(t *testing.T, e *Engine, caller Caller, handle string, depth int) []OutlineEntry {
	t.Helper()
	var children []Outline
	for item := (ReadItem{Handle: handle}); item != (ReadItem{}); {
		response, err := e.Read(context.Background(), ReadRequest{Items: []ReadItem{item}}, caller)
		require.NoError(t, err)
		result := response.Items[0]
		require.Empty(t, result.Error)
		for _, unit := range result.Units {
			if unit.Kind == "outline" {
				children = append(children, *unit.Outline)
			}
		}
		item = ReadItem{Next: result.Next}
	}
	version, _, _ := strings.Cut(handle, "#")
	var entries []OutlineEntry
	for _, child := range children {
		entries = append(entries, OutlineEntry{child, depth})
		entries = append(entries, outlineByLevel(t, e, caller, version+"#"+encodeCitation(child.Citation), depth+1)...)
	}
	return entries
}

func assertNavigationInvariant(t *testing.T, pair operationTwin) {
	t.Helper()
	full := fakeCaller("*")
	for _, v := range pair.a.versions {
		pair.reset()
		a, ea := pair.a.Outline(OutlineRequest{Handle: v.handle}, pair.caller)
		b, eb := pair.b.Outline(OutlineRequest{Handle: v.handle}, pair.caller)
		require.NoError(t, ea)
		pair.compare(t, a, b, ea, eb)
		require.Empty(t, pair.traceA.snapshot())
		require.Empty(t, pair.traceB.snapshot())
		entitled, err := pair.b.Outline(OutlineRequest{Handle: v.handle}, full)
		require.NoError(t, err)
		require.Equal(t, a.Entries, entitled.Entries)
		require.Equal(t, a.Entries, outlineByLevel(t, pair.a, pair.caller, v.handle, 0))
		raw, err := json.Marshal(a)
		require.NoError(t, err)
		for _, private := range []string{"publisher title", "Invented family", "quartz title", "nebula"} {
			require.NotContains(t, string(raw), private)
		}
		for _, entry := range a.Entries {
			handle := v.handle + "#" + encodeCitation(entry.Citation)
			head, entitledHead := navigationHead(t, pair.a, pair.caller, handle), navigationHead(t, pair.b, full, handle)
			require.False(t, entitledHead.TextWithheld)
			entitledHead.TextWithheld = head.TextWithheld
			require.Equal(t, head, entitledHead)
		}
	}
	require.Equal(t, navigationStatus(t, pair.a, pair.caller), navigationStatus(t, pair.b, full))
}

func TestNavigation_StatusNamesDatesAndPositions(t *testing.T) {
	e, _ := buildFixture(t, false)
	ctx := context.Background()
	require.Equal(t, map[string]navigationFields{
		"fw:fw-alpha:1": {"Invented fw-alpha", "Invented", "2099-01-01", 2},
		"fw:fw-alpha:2": {"Invented fw-alpha", "Invented", "2099-01-02", 1},
		"fw:fw-beta:1":  {"Invented fw-beta", "Invented", "2099-01-03", 1},
		"fw:fw-gamma:1": {"Invented fw-gamma", "Invented", "2099-01-04", 1},
	}, navigationStatus(t, e, fakeCaller()))
	search, err := e.Search(ctx, Request{Query: "quartz", Limit: 50}, fakeCaller())
	require.NoError(t, err)
	require.NotEmpty(t, search.Frameworks)
	status := navigationStatus(t, e, fakeCaller())
	for handle, framework := range search.Frameworks {
		require.Equal(t, framework.Name, status[handle].Name)
		require.Equal(t, framework.Publisher, status[handle].Publisher)
	}
	require.NoError(t, execPoolFixture(ctx, e, `ALTER TABLE framework_version DISABLE TRIGGER framework_version_immutable;
 UPDATE framework_version SET released='-infinity' WHERE framework_code='fw-alpha' AND version='2';
 ALTER TABLE framework_version ENABLE TRIGGER framework_version_immutable;
 UPDATE control SET title='' WHERE citation='A-2' AND version_id=(SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='2')`))
	reopened, err := Open(ctx, e.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: e.key})
	require.NoError(t, err)
	fields := navigationStatus(t, reopened, fakeCaller())
	require.Equal(t, navigationFields{"Invented fw-alpha", "Invented", "2099-01-01", 1}, fields["fw:fw-alpha:1"])
	require.Equal(t, navigationFields{"Invented fw-alpha", "Invented", "", 2}, fields["fw:fw-alpha:2"])
	response, err := reopened.CorpusStatus(ctx, StatusRequest{}, fakeCaller())
	require.NoError(t, err)
	raw, err := json.Marshal(response.Versions["fw:fw-alpha:2"])
	require.NoError(t, err)
	require.NotContains(t, string(raw), "released")
	require.NotContains(t, string(raw), "infinity")
	for _, caller := range []Caller{fakeCaller(), fakeCaller("*")} {
		head := navigationHead(t, reopened, caller, "fw:fw-alpha:2#A-1")
		require.Equal(t, &Outline{"A", "family", "Invented quartz safeguard"}, head.Previous)
		require.Equal(t, &Outline{Citation: "A-2", Kind: "control"}, head.Following)
		require.Nil(t, navigationHead(t, reopened, caller, "fw:fw-alpha:2#A").Previous)
		require.Nil(t, navigationHead(t, reopened, caller, "fw:fw-alpha:2#A-3").Following)
	}
}

func execPoolFixture(ctx context.Context, e *Engine, sql string) error {
	_, err := e.db.Exec(ctx, sql)
	return err
}
