//go:build integration && frameworksproof

package build

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestProofBuildFixture_LoadsAndCalibratesWithoutDumpOrEvaluate(t *testing.T) {
	t.Run("uncalibrated", func(t *testing.T) {
		cfg := explicitFixture(t, "fw-proof", "Proof safeguard", "")
		conn := frameworkDB(t)
		before := sortedEnviron()
		opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
		require.NoError(t, ProofBuildFixture(t.Context(), "20990101", cfg, conn, fakeEmbedder{}, opts))
		require.Equal(t, before, sortedEnviron())

		base := filepath.Join(cfg.WorkDir, "20990101")
		for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
			require.FileExists(t, filepath.Join(base, step, "manifest.json"))
		}
		require.NoDirExists(t, filepath.Join(base, "build"))
		require.NoDirExists(t, filepath.Join(base, "evaluate"))
		entries, err := os.ReadDir(base)
		require.NoError(t, err)
		for _, entry := range entries {
			require.False(t, strings.HasPrefix(entry.Name(), ".tmp-"), "leftover temp entry %s", entry.Name())
		}
		_, err = CheckSignableMode(base)
		require.Error(t, err)

		var sealed bool
		var fwCount, verCount, ctrlCount int
		var retrievalRaw []byte
		require.NoError(t, conn.QueryRow(t.Context(), `SELECT versions_sealed,framework_count,version_count,control_count,retrieval_recipe FROM release`).Scan(&sealed, &fwCount, &verCount, &ctrlCount, &retrievalRaw))
		require.True(t, sealed)
		require.Equal(t, []int{1, 1, 2}, []int{fwCount, verCount, ctrlCount})
		var retrieval map[string]any
		require.NoError(t, json.Unmarshal(retrievalRaw, &retrieval))
		require.Equal(t, "placeholder", retrieval["status"])

		var textRows, bodyRows, publicRows, sourceRows int
		require.NoError(t, conn.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM control_text),(SELECT count(*) FROM body_chunk),(SELECT count(*) FROM public_chunk),(SELECT count(*) FROM source_file)`).Scan(&textRows, &bodyRows, &publicRows, &sourceRows))
		require.Equal(t, 2, textRows)
		require.Equal(t, 1, bodyRows)
		require.Equal(t, 2, publicRows)
		require.Equal(t, 1, sourceRows)
	})

	t.Run("calibrated", func(t *testing.T) {
		cfg := explicitFixture(t, "fw-proof", "Proof safeguard", "")
		csv := "id,question,framework_code,version_label,citation_norm,expect_abstain,notes,adjudication,reason,expect_fail\n" +
			"positive,invented positive,fw-proof,v1,A-1,false,,accepted,reviewed,false\n" +
			"negative,invented negative,absent,,,true,,accepted,reviewed,false\n"
		require.NoError(t, os.WriteFile(filepath.Join(cfg.SourceDir, "trachuan", "golden.csv"), []byte(csv), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(cfg.SourceDir, "trachuan", "golden-review.yaml"), []byte(goldenReview(digest([]byte(csv)))), 0600))
		raw, err := json.Marshal(bootstrapRetrievalRecipe())
		require.NoError(t, err)
		var draft steprecipe.Retrieval
		require.NoError(t, json.Unmarshal(raw, &draft))
		engine := frozenCaseEngine{calibrationEngine{map[string]calibrationAnswer{
			"invented positive": {cosine: cosine(.8)},
			"invented negative": {cosine: cosine(.2)},
		}}, steprecipe.CalibrationHash(draft, denseRecipe(), lexical.Recipe1())}
		opener := func(context.Context, *pgx.Conn) (CalibrationEngine, func(), error) { return engine, nil, nil }

		conn := frameworkDB(t)
		before := sortedEnviron()
		opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
		require.NoError(t, ProofBuildFixture(t.Context(), "20990102", cfg, conn, fakeEmbedder{}, opts, opener))
		require.Equal(t, before, sortedEnviron())

		base := filepath.Join(cfg.WorkDir, "20990102")
		require.NoDirExists(t, filepath.Join(base, "build"))
		require.NoDirExists(t, filepath.Join(base, "evaluate"))
		entries, err := os.ReadDir(base)
		require.NoError(t, err)
		for _, entry := range entries {
			require.False(t, strings.HasPrefix(entry.Name(), ".tmp-"), "leftover temp entry %s", entry.Name())
		}

		var retrievalRaw []byte
		require.NoError(t, conn.QueryRow(t.Context(), `SELECT retrieval_recipe FROM release`).Scan(&retrievalRaw))
		var retrieval map[string]any
		require.NoError(t, json.Unmarshal(retrievalRaw, &retrieval))
		require.Equal(t, "measured", retrieval["status"])
		abstention, ok := retrieval["abstention"].(map[string]any)
		require.True(t, ok)
		require.NotEmpty(t, abstention["calibration_sha256"])
		threshold, ok := abstention["threshold"].(float64)
		require.True(t, ok)
		require.GreaterOrEqual(t, threshold, 0.2)
		require.LessOrEqual(t, threshold, 0.8)
	})

	t.Run("mode_isolation_both_recipes_and_directions", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			trial   bool
			rel     string
			wantTag string
		}{
			{"recipe_2", false, "20990103", "proof-fixture-2\n"},
			{"recipe_4", true, "20990104", "proof-fixture-4\n"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cfg := explicitFixture(t, "fw-iso", "Isolation safeguard", "")
				csv := "id,question,framework_code,version_label,citation_norm,expect_abstain,notes,adjudication,reason,expect_fail\n" +
					"positive,p,fw-iso,v1,A-1,false,,accepted,reviewed,false\n" +
					"negative,n,absent,,,true,,accepted,reviewed,false\n"
				require.NoError(t, os.WriteFile(filepath.Join(cfg.SourceDir, "trachuan", "golden.csv"), []byte(csv), 0600))
				require.NoError(t, os.WriteFile(filepath.Join(cfg.SourceDir, "trachuan", "golden-review.yaml"), []byte(goldenReview(digest([]byte(csv)))), 0600))

				var opener CalibrationOpener
				if tc.trial {
					reg, regErr := SourceRegistryAt(cfg.RegistryPath, parse.Default())
					require.NoError(t, regErr)
					r4, r4Err := buildRecipeFor(4, reg)
					require.NoError(t, r4Err)
					raw4, err4 := json.Marshal(r4.Parameters["retrieval_recipe"])
					require.NoError(t, err4)
					draft4, decErr := steprecipe.DecodeRetrieval(raw4)
					require.NoError(t, decErr)
					eng := trialEngine{
						fourEngine: fourEngine{hash: steprecipe.CalibrationHash(draft4, denseRecipe(), lexical.Recipe1()), low: 0.2},
						entitled:   fourEngine{hash: steprecipe.EntitledCalibrationHash(draft4, denseRecipe(), lexical.Recipe1()), low: 0.4},
					}
					opener = func(context.Context, *pgx.Conn) (CalibrationEngine, func(), error) { return eng, nil, nil }
				} else {
					raw, err := json.Marshal(bootstrapRetrievalRecipe())
					require.NoError(t, err)
					var draft steprecipe.Retrieval
					require.NoError(t, json.Unmarshal(raw, &draft))
					eng := frozenCaseEngine{calibrationEngine{map[string]calibrationAnswer{
						"p": {cosine: cosine(.8)},
						"n": {cosine: cosine(.2)},
					}}, steprecipe.CalibrationHash(draft, denseRecipe(), lexical.Recipe1())}
					opener = func(context.Context, *pgx.Conn) (CalibrationEngine, func(), error) { return eng, nil, nil }
				}

				conn := frameworkDB(t)
				fixtureOpts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, TrialRetrieval4: tc.trial}
				require.NoError(t, ProofBuildFixture(t.Context(), tc.rel, cfg, conn, fakeEmbedder{}, fixtureOpts, opener))

				base := filepath.Join(cfg.WorkDir, tc.rel)
				marker, err := os.ReadFile(filepath.Join(base, ".run-mode"))
				require.NoError(t, err)
				require.Equal(t, tc.wantTag, string(marker))
				snapMarker, err := os.ReadFile(filepath.Join(base, "snapshot", ".run-mode"))
				require.NoError(t, err)
				require.Equal(t, tc.wantTag, string(snapMarker))

				for _, realTrial := range []bool{false, true} {
					realOpts := RunOptions{
						Config:          cfg,
						ParserTable:     parse.Default(),
						OCRCapture:      &fakeCapture{},
						TrialRetrieval4: realTrial,
					}
					realErr := RunWithOptions(t.Context(), tc.rel, io.Discard, fakeEmbedder{}, nil, realOpts, opener)
					require.Error(t, realErr)
					require.Contains(t, realErr.Error(), "run mode")
				}

				realRel := tc.rel + "_1"
				realOpts := RunOptions{
					Config:          cfg,
					ParserTable:     parse.Default(),
					OCRCapture:      &fakeCapture{},
					TrialRetrieval4: tc.trial,
				}
				realErr := RunWithOptions(t.Context(), realRel, io.Discard, fakeEmbedder{}, nil, realOpts, opener)
				require.Error(t, realErr)
				require.Contains(t, realErr.Error(), "database builder unavailable")
				realBase := filepath.Join(cfg.WorkDir, realRel)
				require.FileExists(t, filepath.Join(realBase, "embed", "manifest.json"))

				conn2 := frameworkDB(t)
				for _, fixTrial := range []bool{false, true} {
					badFixtureOpts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, TrialRetrieval4: fixTrial}
					fixErr := ProofBuildFixture(t.Context(), realRel, cfg, conn2, fakeEmbedder{}, badFixtureOpts, opener)
					require.Error(t, fixErr)
					require.Contains(t, fixErr.Error(), "run mode")
				}
			})
		}
	})
}
