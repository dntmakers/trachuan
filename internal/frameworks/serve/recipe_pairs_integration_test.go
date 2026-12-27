//go:build integration

package serve

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func TestOpenValidatesRecipePairs(t *testing.T) {
	data, err := os.ReadFile("../steprecipe/testdata/recipe-pairs.json")
	require.NoError(t, err)
	var fixtures []struct {
		Snapshot map[string]any `json:"snapshot"`
		Parse    map[string]any `json:"parse"`
		Valid    bool           `json:"valid"`
	}
	require.NoError(t, json.Unmarshal(data, &fixtures))
	engine, _ := buildFixture(t, false)
	ctx := context.Background()
	require.NoError(t, rowfixture.UseSchema(ctx, engine.db, 2))
	open := func(snapshot, parseRecipe map[string]any, valid bool) {
		t.Helper()
		s, marshalErr := json.Marshal(snapshot)
		require.NoError(t, marshalErr)
		p, marshalErr := json.Marshal(parseRecipe)
		require.NoError(t, marshalErr)
		_, execErr := engine.db.Exec(ctx, `UPDATE release SET snapshot_recipe=$1::jsonb,parse_recipe=$2::jsonb WHERE singleton`, s, p)
		require.NoError(t, execErr)
		_, openErr := Open(ctx, engine.db, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: engine.key})
		if valid {
			require.NoError(t, openErr)
		} else {
			require.ErrorIs(t, openErr, ErrUnavailable)
		}
	}
	for _, tc := range fixtures {
		open(tc.Snapshot, tc.Parse, tc.Valid)
	}
	t.Run("PDF runtime required", func(t *testing.T) {
		var copies []struct {
			Snapshot map[string]any `json:"snapshot"`
			Parse    map[string]any `json:"parse"`
		}
		require.NoError(t, json.Unmarshal(data, &copies))
		s, p := copies[1].Snapshot, copies[1].Parse
		entry := parse.Default()["iso27002-2022-pdf"]
		binding := steprecipe.BindingFor("iso27002-2022-pdf", entry).Map()
		binding["ocr_pages"] = false
		params := p["parameters"].(map[string]any)
		params["parsers"] = []any{binding}
		params["pdf_runtime_sha256"] = strings.Repeat("a", 64)
		open(s, p, true)
		delete(params, "pdf_runtime_sha256")
		open(s, p, false)
	})
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any, map[string]any)
	}{
		{"extra snapshot field", func(s, _ map[string]any) { s["parameters"].(map[string]any)["extra"] = 1 }},
		{"selection type", func(s, _ map[string]any) { s["parameters"].(map[string]any)["ocr_selection"] = true }},
		{"extra parse field", func(_, p map[string]any) { p["parameters"].(map[string]any)["extra"] = 1 }},
		{"gate type", func(_, p map[string]any) { p["parameters"].(map[string]any)["ocr_gate"] = true }},
		{"pages type", func(_, p map[string]any) {
			p["parameters"].(map[string]any)["parsers"].([]any)[0].(map[string]any)["ocr_pages"] = 1
		}},
		{"extra runtime", func(_, p map[string]any) {
			p["parameters"].(map[string]any)["pdf_runtime_sha256"] = strings.Repeat("a", 64)
		}},
		{"forged runtime", func(_, p map[string]any) {
			params := p["parameters"].(map[string]any)
			params["parsers"].([]any)[0].(map[string]any)["layout"] = true
			params["pdf_runtime_sha256"] = strings.Repeat("a", 64)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var copies []struct {
				Snapshot map[string]any `json:"snapshot"`
				Parse    map[string]any `json:"parse"`
				Valid    bool           `json:"valid"`
			}
			require.NoError(t, json.Unmarshal(data, &copies))
			s, p := copies[1].Snapshot, copies[1].Parse
			tc.mutate(s, p)
			open(s, p, false)
		})
	}
}
