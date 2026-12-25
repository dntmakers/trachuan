//go:build integration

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

type frozenCaseEngine struct {
	calibrationEngine
	hash string
}

func (e frozenCaseEngine) CalibrationRecipeHash() string { return e.hash }

func inventedCalibration(t *testing.T) (string, CalibrationOpener) {
	t.Helper()
	csv := "id,question,framework_code,version_label,citation_norm,expect_abstain,notes,adjudication,reason,expect_fail\n" +
		"positive,invented positive,fw-beta,v1,A-2,false,,accepted,reviewed,false\n" +
		"negative,invented negative,absent,,,true,,accepted,reviewed,false\n"
	goldenInput(t, "golden.csv", csv)
	goldenInput(t, "golden-review.yaml", goldenReview(digest([]byte(csv))))
	raw, err := json.Marshal(bootstrapRetrievalRecipe())
	require.NoError(t, err)
	var draft steprecipe.Retrieval
	require.NoError(t, json.Unmarshal(raw, &draft))
	engine := frozenCaseEngine{calibrationEngine{map[string]calibrationAnswer{
		"invented positive": {cosine: cosine(.8)}, "invented negative": {cosine: cosine(.2)},
	}}, steprecipe.CalibrationHash(draft, denseRecipe(), lexical.Recipe1())}
	return digest([]byte(csv)), func(context.Context, *pgx.Conn) (CalibrationEngine, func(), error) { return engine, nil, nil }
}

func TestEvaluationStep_RejectsCalibrationFromDifferentCases(t *testing.T) {
	work := fixture(t)
	caseHash, opener := inventedCalibration(t)
	db := sourceTestDatabase{conn: frameworkDB(t)}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	require.NoError(t, testRunWithOptions(t.Context(), "20990101", io.Discard, fakeEmbedder{}, fourDatabase{db}, opts, opener))
	base := filepath.Join(work, "20990101")
	dir := filepath.Join(base, "build")
	record := readRows[CalibrationRecord](t, filepath.Join(dir, "calibration.json"))[0]
	require.Equal(t, caseHash, record.CaseFileSHA256)
	record.CaseFileSHA256 = digest([]byte("other invented cases"))
	data, err := json.Marshal(record)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "calibration.json"), data, 0600))
	built := readRows[buildManifest](t, filepath.Join(dir, "build.json"))[0]
	built.CalibrationSHA256 = digest(data)
	built.RetrievalRecipe = measuredRetrievalRecipe(record.Threshold, built.CalibrationSHA256)
	raw, err := json.Marshal(built)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "build.json"), raw, 0600))
	resealStepManifest(t, dir)
	err = evaluateStep(t.Context(), base, t.TempDir(), DatabaseRequest{Rel: "20990101"}, db, testStepSnapshot(t, base, parse.Default()))
	require.ErrorContains(t, err, "calibration case file mismatch")
}
