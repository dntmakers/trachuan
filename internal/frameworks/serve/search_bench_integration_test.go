//go:build integration

package serve

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/testframeworks"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func buildBenchFixture(b *testing.B, recipeVersion int) *Engine {
	b.Helper()
	ctx := context.Background()
	admin, base, err := testpg.OpenAdministrator(ctx)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = admin.Close(ctx) })
	name, runKey, err := testpg.CreateCorpus(ctx, admin, fmt.Sprintf("%s/r%d", b.Name(), recipeVersion))
	if err != nil {
		b.Fatal(err)
	}
	frameworkName := strings.Replace(name, "corpus_vn_", "frameworks_", 1)
	if dropped, dropErr := testpg.DropMarkedCorpus(ctx, admin, name, runKey); dropErr != nil || !dropped {
		b.Fatalf("drop reserved corpus: dropped=%v err=%v", dropped, dropErr)
	}
	if err = execFixture(ctx, admin, "CREATE DATABASE "+pgx.Identifier{frameworkName}.Sanitize()); err != nil {
		b.Fatal(err)
	}
	if err = execFixture(ctx, admin, "COMMENT ON DATABASE "+pgx.Identifier{frameworkName}.Sanitize()+" IS '{\"run_key\":\""+runKey+"\"}'"); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if dropped, dropErr := testpg.DropMarkedCorpus(ctx, admin, frameworkName, runKey); dropErr != nil || !dropped {
			b.Errorf("drop benchmark database: dropped=%v err=%v", dropped, dropErr)
		}
	})
	base.Path = "/" + frameworkName
	conn, err := pgx.Connect(ctx, base.String())
	if err != nil {
		b.Fatal(err)
	}
	for _, ext := range []string{"vector", "ltree"} {
		if err = execFixture(ctx, conn, "CREATE EXTENSION IF NOT EXISTS "+pgx.Identifier{ext}.Sanitize()); err != nil {
			_ = conn.Close(ctx)
			b.Fatal(err)
		}
	}
	root := b.TempDir()
	writeBenchSources(b, root)
	var progress bytes.Buffer
	opts := testframeworks.RunOptions()
	opts.ParserTable = parse.Default()
	err = build.RunWithOptions(ctx, "20990101", &progress, syntheticEmbedder{}, fixtureDatabase{conn: conn}, opts, openFixtureCalibration)
	if closeErr := conn.Close(ctx); closeErr != nil {
		b.Fatal(closeErr)
	}
	if err != nil {
		b.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, base.String())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	if recipeVersion == 4 {
		raw, marshalErr := json.Marshal(rankRecipe())
		if marshalErr != nil {
			b.Fatal(marshalErr)
		}
		var wire map[string]any
		if unmarshalErr := json.Unmarshal(raw, &wire); unmarshalErr != nil {
			b.Fatal(unmarshalErr)
		}
		wire["version"], wire["status"] = 4, "measured"
		a := wire["abstention"].(map[string]any)
		a["status"], a["threshold"], a["entitled_threshold"], a["calibration_sha256"] = "measured", .5, 2, strings.Repeat("a", 64)
		wire["families"] = [][2]string{{"fw-alpha", "fw-alpha"}, {"fw-beta", "fw-beta"}, {"fw-gamma", "fw-gamma"}}
		if _, err = pool.Exec(ctx, `UPDATE release SET retrieval_recipe=$1::jsonb`, wire); err != nil {
			b.Fatal(err)
		}
	}
	engine, err := Open(ctx, pool, syntheticQuery{}, Options{Pair: writerPin(), ParserTable: parse.Default(), CursorKey: []byte(strings.Repeat("s", 32))})
	if err != nil {
		b.Fatal(err)
	}
	return engine
}

func writeBenchSources(b *testing.B, root string) {
	b.Helper()
	source, work := filepath.Join(root, "source"), filepath.Join(root, "work")
	if err := os.MkdirAll(filepath.Join(source, "trachuan"), 0700); err != nil {
		b.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sources"), 0700); err != nil {
		b.Fatal(err)
	}
	b.Chdir(root)
	b.Setenv("FRAMEWORKS_SOURCE_DIR", source)
	b.Setenv("FRAMEWORKS_WORK_DIR", work)
	b.Setenv("TMPDIR", root)
	var registry, titles strings.Builder
	registry.WriteString("frameworks:\n")
	titles.WriteString("code,version,citation,title\n")
	editions := []fixtureEdition{
		{"fw-alpha", "1", "licensed"}, {"fw-alpha", "2", "licensed"},
		{"fw-beta", "1", "free"}, {"fw-gamma", "1", "licensed"},
	}
	for i, v := range editions {
		body := strings.Repeat("Invented quartz assurance. ", 20)
		data := []byte(fmt.Sprintf(`{"catalog":{"groups":[{"id":"a","title":%q,"controls":[{"id":"a-1","title":%q,"parts":[{"prose":%q}]},{"id":"a-2","title":"Invented quartz title two","parts":[{"prose":"Invented quartz second safeguard."}]},{"id":"a-3","title":"Invented quartz title three","parts":[{"prose":"Invented quartz third safeguard."}]}]}]}}`, "Invented family "+v.code+" "+v.version, "Invented quartz publisher title", body))
		name := v.code + "-" + v.version + ".json"
		if err := os.WriteFile(filepath.Join(source, name), data, 0600); err != nil {
			b.Fatal(err)
		}
		//nolint:misspell // Registry field names follow the schema.
		if _, err := fmt.Fprintf(&registry, "  - code: %s\n    version: '%s'\n    name: Invented %s\n    publisher: Invented\n    language: en\n    access: %s\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    released: '2099-01-%02d'\n    ordinal: %d\n    aliases: ['%s standard']\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 4\n    files:\n      - path: %s\n        sha256: %x\n        size: %d\n        role: catalog\n        format: oscal-json\n", v.code, v.version, v.code, v.access, i+1, i+1, v.code, name, sha256.Sum256(data), len(data)); err != nil {
			b.Fatal(err)
		}
		for _, citation := range []string{"A", "A-1", "A-2", "A-3"} {
			if _, err := fmt.Fprintf(&titles, "%s,%s,%s,Invented quartz safeguard\n", v.code, v.version, citation); err != nil {
				b.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(root, "sources/frameworks.yaml"), []byte(registry.String()), 0600); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "trachuan/titles.csv"), []byte(titles.String()), 0600); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkSearchIntegration(b *testing.B) {
	e2 := buildBenchFixture(b, 2)
	e4 := buildBenchFixture(b, 4)
	ctx := context.Background()
	caller := fakeCaller("*")
	filtered := map[string][]string{"frameworks": {"fw-alpha", "fw-gamma"}}
	cases := []struct {
		name   string
		engine *Engine
		req    Request
	}{
		{"recipe2_open", e2, Request{Query: "quartz"}},
		{"recipe2_filtered", e2, Request{Query: "quartz", Filters: filtered}},
		{"recipe4_open", e4, Request{Query: "quartz"}},
		{"recipe4_filtered", e4, Request{Query: "quartz", Filters: filtered}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			res, err := tc.engine.Search(ctx, tc.req, caller)
			if err != nil || len(res.Hits) == 0 {
				b.Fatalf("warmup search failed: hits=%d err=%v", len(res.Hits), err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				res, err = tc.engine.Search(ctx, tc.req, caller)
				if err != nil || len(res.Hits) == 0 {
					b.Fatalf("search failed: hits=%d err=%v", len(res.Hits), err)
				}
			}
		})
	}
}
