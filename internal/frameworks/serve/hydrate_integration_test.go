//go:build integration

package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func setSecondChunks(t *testing.T, e *Engine, content string) {
	t.Helper()
	tag, err := e.db.Exec(context.Background(), `UPDATE body_chunk SET content=`+content+` WHERE control_id=(SELECT c.id FROM control c JOIN framework_version v ON v.id=c.version_id
 WHERE v.framework_code='fw-alpha' AND v.version='2' AND c.citation='A-2')`)
	require.NoError(t, err)
	require.Positive(t, tag.RowsAffected())
}

func TestSearch_BoundsTheTextBeforeItLeavesTheDatabase(t *testing.T) {
	ctx := context.Background()
	full, reduced := fakeCaller("*"), fakeCaller()
	built, trace := buildFixture(t, false)
	setTextSource(t, built, "fw-alpha", "2", "ocr")
	for _, version := range []int{2, 3} {
		for path, query := range map[string]string{"lookup": "fw-alpha A-2", "chunk": "quartz"} {
			t.Run(fmt.Sprintf("schema %d %s", version, path), func(t *testing.T) {
				setSecondText(t, built, `title_original='Invented',body='Invented',notes='{}',tables='{}'`)
				e := openSchema(t, built, version)
				received := countReceived(t, e)
				search := func(caller Caller) (string, []Hit) {
					t.Helper()
					trace.reset()
					response, err := e.Search(ctx, Request{Query: query, Limit: 50}, caller)
					require.NoError(t, err)
					trace.assertProjection(t, e.project(caller).readable)
					data, err := json.Marshal(response)
					require.NoError(t, err)
					return string(data), response.Hits
				}
				want, _ := search(reduced)
				setSecondChunks(t, e, `repeat('é',1000000)`)
				setSecondText(t, e, mostText)
				_, most := search(full)
				at := slices.IndexFunc(most, func(h Hit) bool { return h.Handle == markedControl })
				require.GreaterOrEqual(t, at, 0)
				require.Greater(t, len(most), 1)
				require.Equal(t, path == "lookup", most[at].Lookup != nil)
				require.NotEmpty(t, most[at].TitleOriginal)
				require.NotEmpty(t, most[at].Snippet)
				require.Equal(t, "ocr", most[at].TextSource)
				bare := slices.Clone(most)
				bare[at].TitleOriginal, bare[at].Snippet, bare[at].TextSource = "", "", ""
				for _, change := range []string{
					`title_original=title_original||'a'`, `body=repeat('a',2000001)`,
					`title_original='',body='',tables='{}',notes=array_fill(''::text,ARRAY[2000001])`,
				} {
					setSecondText(t, e, change)
					received.Store(0)
					_, got := search(full)
					require.Less(t, received.Load(), int64(100_000), change)
					require.Equal(t, bare, got, change)
					raw, _ := search(reduced)
					require.Equal(t, want, raw, change)
					setSecondText(t, e, mostText)
				}
				setSecondChunks(t, e, `content||'a'`)
				received.Store(0)
				_, got := search(full)
				if path == "chunk" {
					require.Less(t, received.Load(), int64(100_000))
					require.Equal(t, bare, got)
				} else {
					require.Equal(t, most, got)
				}
				raw, _ := search(reduced)
				require.Equal(t, want, raw)
			})
		}
	}
}
