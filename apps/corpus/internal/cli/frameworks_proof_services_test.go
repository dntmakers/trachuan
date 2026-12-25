//go:build frameworksproof

package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	lawbuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func proofServicesConfig(t *testing.T) build.Config {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work := proofTestRoot(t)
	require.NoError(t, os.Mkdir(filepath.Join(work, "tmp"), 0700))
	return build.Config{WorkDir: work, BuilderDatabaseURL: "postgres://builder@127.0.0.1:1/corpus", PgDumpPath: "/invented/pg_dump", PgRestorePath: "/invented/pg_restore"}
}

func TestProofBuilderConfig_MatchesTheBuildConfiguration(t *testing.T) {
	cfg := proofServicesConfig(t)
	work, builder, err := proofBuilderConfig(cfg)
	require.NoError(t, err)
	require.Equal(t, cfg.WorkDir, work)
	require.Equal(t, lawbuild.Config{BuilderURL: cfg.BuilderDatabaseURL, Template: "corpus_template", PgDump: cfg.PgDumpPath, PgRestore: cfg.PgRestorePath, TempDir: filepath.Join(work, "tmp")}, builder)
	cfg.BuilderTemplate = "invented_template"
	_, builder, err = proofBuilderConfig(cfg)
	require.NoError(t, err)
	require.Equal(t, "invented_template", builder.Template)
	database, err := newProofRunDatabase(nil, cfg, parse.Default(), &proof.RunServices{})
	require.NoError(t, err)
	require.Equal(t, work, database.work)
	require.Equal(t, builder, database.cfg)

	for name, tc := range map[string]struct {
		change func(*build.Config)
		want   string
	}{
		"builder error":       {func(c *build.Config) { c.BuilderDatabaseErr = errors.New("invented private value") }, proof.CodeRuntime},
		"builder missing":     {func(c *build.Config) { c.BuilderDatabaseURL = "" }, proof.CodeRuntime},
		"dump error":          {func(c *build.Config) { c.PgDumpErr = errors.New("invented private value") }, proof.CodeRuntime},
		"dump missing":        {func(c *build.Config) { c.PgDumpPath = "" }, proof.CodeRuntime},
		"restore error":       {func(c *build.Config) { c.PgRestoreErr = errors.New("invented private value") }, proof.CodeRuntime},
		"restore missing":     {func(c *build.Config) { c.PgRestorePath = "" }, proof.CodeRuntime},
		"temporary directory": {func(c *build.Config) { c.TempDir = filepath.Dir(c.WorkDir) }, proof.CodeUnsafePath},
		"work directory link": {func(c *build.Config) {
			link := filepath.Join(proofTestRoot(t), "link")
			require.NoError(t, os.Symlink(c.WorkDir, link))
			c.WorkDir = link
		}, proof.CodeUnsafePath},
	} {
		t.Run(name, func(t *testing.T) {
			broken := cfg
			tc.change(&broken)
			_, _, err := proofBuilderConfig(broken)
			require.Equal(t, tc.want, proof.Code(err))
			require.NotContains(t, err.Error(), "private value")
			_, err = newProofRunDatabase(nil, broken, parse.Default(), &proof.RunServices{})
			require.Equal(t, tc.want, proof.Code(err))
		})
	}
}

func proofEmbedderServer(t *testing.T, recipe embedding.Recipe, questions *[]string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/recipe") {
			_ = json.NewEncoder(w).Encode(map[string]any{"protocol_version": 1, "recipe": recipe, "recipe_hash": recipe.Hash()})
			return
		}
		*questions = append(*questions, r.URL.Path)
		http.Error(w, "invented", http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestOpenProofRunServices_ChecksBothServicesFirst(t *testing.T) {
	dense, err := json.Marshal(steprecipe.Dense())
	require.NoError(t, err)
	var embeds []string
	queries, documents := proofEmbedderServer(t, embedding.QueryRecipe1(), &embeds), proofEmbedderServer(t, embedding.DocumentRecipe1(), &embeds)
	frozen := func(evidence ...build.GoldenCase) *proof.Frozen {
		return &proof.Frozen{
			ID:       strings.Repeat("ab", 16),
			Baseline: proof.FrozenBaseline{Active: proof.FrozenActiveBaseline{Rel: "20990101"}},
			Runtime:  proof.FrozenRuntime{Current: dense, Predecessor: dense, Recorded: map[string]json.RawMessage{"two": dense, "eight": dense}},
			Evidence: map[string]proof.FrozenEvidence{"20990101": {Cases: evidence}},
		}
	}
	services, err := openProofRunServices(t.Context(), build.Config{QueryEmbedderURL: queries, EmbedderURL: documents}, frozen())
	require.NoError(t, err)
	require.NotNil(t, services.Queries())
	require.Empty(t, embeds)
	for name, cfg := range map[string]build.Config{
		"query address":    {QueryEmbedderURL: "https://example.invalid", EmbedderURL: documents},
		"document address": {QueryEmbedderURL: queries, EmbedderURL: "https://example.invalid"},
		"query recipe":     {QueryEmbedderURL: documents, EmbedderURL: documents},
		"document recipe":  {QueryEmbedderURL: queries, EmbedderURL: queries},
	} {
		services, err = openProofRunServices(t.Context(), cfg, frozen(build.GoldenCase{Question: "invented"}))
		require.Nil(t, services, name)
		require.Equal(t, proof.CodeRuntime, proof.Code(err), name)
		require.Empty(t, embeds, name)
	}
	_, err = openProofRunServices(t.Context(), build.Config{QueryEmbedderURL: queries, EmbedderURL: documents}, frozen(build.GoldenCase{Question: "invented"}))
	require.Equal(t, proof.CodeRuntime, proof.Code(err))
	require.NotEmpty(t, embeds)
}
