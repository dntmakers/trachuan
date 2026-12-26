//go:build integration && frameworksproof

package build

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestCompareProofSigned_SealedTrial(t *testing.T) {
	for _, tc := range []struct {
		name, added string
		reason      string
	}{
		{"equal CSVs", "", ""},
		{"different CSVs", "added,invented positive,fw-alpha,v1,A,false,,rejected,reviewed,false\n", ""},
		{"changed question", "question", questionReason},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			_, opener := inventedCalibration(t)
			source := os.Getenv("FRAMEWORKS_SOURCE_DIR")
			goldenInput(t, "titles.csv", "code,version,citation,title\nfw-alpha,v1,A,Family\nfw-alpha,v1,A-2,Control\nfw-alpha,v1,A-2(1),Child\n")
			floors := "baselines:\n" + floorEntry(50, "")
			goldenInput(t, "floors.yaml", floors)
			require.NoError(t, os.WriteFile("sources/frameworks-floors.yaml", []byte(floors), 0600))
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
			run := func(rel string) {
				require.NoError(t, testRunWithOptions(t.Context(), rel, io.Discard, fakeEmbedder{}, fourDatabase{sourceTestDatabase{conn: frameworkDB(t)}}, opts, opener))
			}
			read := func(rel, name string) []byte {
				raw, err := os.ReadFile(filepath.Join(work, rel, name))
				require.NoError(t, err)
				return raw
			}
			sealed := func(rel string) ProofComparedRelease {
				data, err := readTestDatabaseInputs(filepath.Join(work, rel), parse.Default())
				require.NoError(t, err)
				return ProofComparedRelease{Report: read(rel, "evaluate/report.json"), Golden: read(rel, "snapshot/trachuan/golden.csv"), Cases: data.cases}
			}
			run(compareOldRelease)
			signed := sealed(compareOldRelease)

			pred := stagePredecessor(t, source, work, compareOldRelease)
			identity := read(compareOldRelease, "evaluate/"+downstreamIdentityOutput)
			goldenInput(t, "previous-report.json", string(signed.Report))
			goldenInput(t, "previous-identity.jsonl", string(identity))
			golden := string(signed.Golden) + tc.added
			if tc.added == "question" {
				golden = string(signed.Golden[:len(signed.Golden)-len("negative,invented negative,absent,,,true,,accepted,reviewed,false\n")]) + "negative,changed negative,absent,,,true,,accepted,reviewed,false\n"
			}
			goldenInput(t, "golden.csv", golden)
			goldenInput(t, "golden-review.yaml", goldenReview(digest([]byte(golden))))
			opts.verifyPredecessor = fakePredecessorVerifier(t, compareOldRelease, fakePredecessorManifest(compareOldRelease, digest(signed.Report), digest(identity)), pred.manifest, pred.bundle, nil)
			opts.TrialRetrieval4 = true
			raw, err := json.Marshal(expectedFourBuild([][2]string{{"fw-alpha", "fw-alpha"}, {"fw-beta", "fw-beta"}}).Parameters["retrieval_recipe"])
			require.NoError(t, err)
			draft, err := steprecipe.DecodeRetrieval(raw)
			require.NoError(t, err)
			opener = func(context.Context, *pgx.Conn) (CalibrationEngine, func(), error) {
				return trialEngine{fourEngine: fourEngine{steprecipe.CalibrationHash(draft, denseRecipe(), lexical.Recipe1()), .2}, entitled: fourEngine{steprecipe.EntitledCalibrationHash(draft, denseRecipe(), lexical.Recipe1()), .4}}, nil, nil
			}
			run(compareNewRelease)
			after := sealed(compareNewRelease)
			var report EvaluationReport
			require.NoError(t, json.Unmarshal(after.Report, &report))
			sidecar := read(compareNewRelease, "evaluate/"+pairedAbstentionOutput)

			got, err := CompareProofSigned(signed, after, sidecar)
			require.NoError(t, err)
			require.Equal(t, report.PreviousDiff, got.Diff)
			require.JSONEq(t, string(sidecar), string(marshalFixture(t, got.Abstention)))
			require.Equal(t, tc.reason != "", got.Abstention.Reason == questionReason)
			require.Equal(t, tc.reason != "", len(got.Changes.Question) == 1)
		})
	}
}
