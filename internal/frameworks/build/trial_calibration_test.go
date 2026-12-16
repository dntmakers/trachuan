package build

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type trialEngine struct {
	fourEngine
	entitled fourEngine
	fail     bool
}

func (e trialEngine) EntitledCalibrationRecipeHash() string { return e.entitled.hash }
func (e trialEngine) EntitledCalibrationSearch(ctx context.Context, q string) (*float64, bool, error) {
	if e.fail {
		return nil, false, errors.New("invented failure")
	}
	return e.entitled.CalibrationSearch(ctx, q)
}

func TestTrialRetrievalFour_RequiresBothPaths(t *testing.T) {
	m, records, caseHash := fourArtifact(t)
	d := databaseInputs{build: m.Recipe, caseHash: caseHash, cases: []GoldenCase{{ID: "one", Question: "p", Adjudication: "accepted", Access: "free"}, {ID: "two", Question: "n", Adjudication: "accepted", Negative: true}}}
	public := fourEngine{records["public"].(CalibrationRecord).EngineRecipeSHA256, .15}
	entitled := fourEngine{records["entitled"].(CalibrationRecord).EngineRecipeSHA256, .5}
	for name, tc := range map[string]struct {
		engine CalibrationEngine
		want   string
	}{
		"unavailable": {public, "entitled calibration engine unavailable"},
		"error":       {trialEngine{public, entitled, true}, "calibration execution failed"},
		"wrong hash":  {trialEngine{public, public, false}, "calibration engine recipe mismatch"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			closed := false
			opener := func(context.Context, *pgx.Conn) (CalibrationEngine, func(), error) {
				return tc.engine, func() { closed = true }, nil
			}
			_, _, err := calibrateBuild(t.Context(), nil, dir, d, opener, nil)
			require.ErrorContains(t, err, tc.want)
			require.True(t, closed)
			require.NoFileExists(t, filepath.Join(dir, "calibration.json"))
		})
	}
}

func TestTrialRetrievalFour_BindsFrozenFamiliesAndThresholds(t *testing.T) {
	reg := &registry.Registry{Frameworks: []registry.Framework{
		{Code: "fw-alpha", Version: "v2", Parser: "invented"},
		{Code: "cisbenchubuntu-demo", Version: "v1", Parser: "invented", CitationScheme: "cis-benchmark"},
		{Code: "fw-alpha", Version: "v1", Parser: "invented"},
		{Code: "cisbenchdebian", Version: "v1", CitationScheme: "cis-benchmark"},
	}}
	expected, records, caseHash := fourArtifact(t)
	draft, err := buildRecipeFor(4, reg)
	require.NoError(t, err)
	require.Equal(t, expected.Recipe, draft)
	pair := calibrationPair{Version: 2, Public: records["public"].(CalibrationRecord), Entitled: records["entitled"].(CalibrationRecord)}
	dir := t.TempDir()
	db := &releaseRecorder{}
	hash, measured, err := persistCalibration(t.Context(), db, dir, databaseInputs{build: draft, caseHash: caseHash}, pair)
	require.NoError(t, err)
	expected.RetrievalRecipe["abstention"].(map[string]any)["calibration_sha256"] = hash
	require.Equal(t, expected.RetrievalRecipe, measured)
	require.Equal(t, measured, db.args[0])
	require.Equal(t, expected.Recipe, draft)
	require.Equal(t, []calibrationPair{pair}, readRows[calibrationPair](t, filepath.Join(dir, "calibration.json")))
	reg.Frameworks = append(reg.Frameworks, registry.Framework{Code: "cisbenchubuntu-demo", Version: "v2", Parser: "invented"})
	_, err = buildRecipeFor(4, reg)
	require.ErrorContains(t, err, "conflicting retrieval families")
}
