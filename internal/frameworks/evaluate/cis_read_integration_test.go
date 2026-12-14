//go:build integration

package evaluate

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/stretchr/testify/require"
)

func TestCISBenchmark_SplitReadAccessChange(t *testing.T) {
	ctx := context.Background()
	conn, _ := cisCitationFixture(t)
	body := strings.Repeat("Invented procedure text. ", 3000)
	_, err := conn.Exec(ctx, `UPDATE control_text SET title_original='Invented original title',body=$1,notes=ARRAY['Invented private note'],tables=ARRAY['Invented private table'] WHERE control_id=5`, body)
	require.NoError(t, err)
	engine, closeEngine, err := fixtureOpener(ctx, conn, []byte(strings.Repeat("k", 32)))
	require.NoError(t, err)
	defer closeEngine()
	assertCISBenchmarkSplitRead(t, ctx, engine, body)
}

func assertCISBenchmarkSplitRead(t *testing.T, ctx context.Context, engine Engine, body string) {
	t.Helper()
	const handle = "fw:cisbenchgcpfoundation:v5.0.1#1.1"
	full, err := engine.Read(ctx, serve.ReadRequest{Items: []serve.ReadItem{{Handle: handle}}}, fullCaller())
	require.NoError(t, err)
	require.Len(t, full.Items, 1)
	require.Empty(t, full.Items[0].Error)
	require.NotEmpty(t, full.Items[0].Next)
	continued, err := engine.Read(ctx, serve.ReadRequest{Items: []serve.ReadItem{{Next: full.Items[0].Next}}}, freeCaller())
	require.NoError(t, err)
	require.Len(t, continued.Items, 1)
	require.Equal(t, "invalid_next", continued.Items[0].Error)
	reduced, err := engine.Read(ctx, serve.ReadRequest{Items: []serve.ReadItem{{Handle: handle}}}, freeCaller())
	require.NoError(t, err)
	require.True(t, reduced.Items[0].Units[0].Head.TextWithheld)
	for _, unit := range reduced.Items[0].Units {
		require.Contains(t, []string{"head", "mapping", "outline"}, unit.Kind)
		require.Empty(t, unit.Text)
	}
	var collected strings.Builder
	item := full.Items[0]
	for page := 0; ; page++ {
		require.Less(t, page, 20)
		for _, unit := range item.Units {
			if unit.Kind == "body" {
				collected.WriteString(unit.Text)
			}
		}
		if item.Next == "" {
			require.True(t, item.Complete)
			break
		}
		response, readErr := engine.Read(ctx, serve.ReadRequest{Items: []serve.ReadItem{{Next: item.Next}}}, fullCaller())
		require.NoError(t, readErr)
		require.Len(t, response.Items, 1)
		item = response.Items[0]
		require.Empty(t, item.Error)
	}
	require.Equal(t, body, collected.String())
}
