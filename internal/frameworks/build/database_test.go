package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type fakeDatabase struct{ failure error }

func (fakeDatabase) syntheticDownstream() bool { return true }

func syntheticDownstreamProjector(_ context.Context, _ *pgx.Conn, rel string) (downstream.Identity, error) {
	return downstream.Identity{
		Header: downstream.IdentityHeader{
			Version:  downstream.FormatVersion,
			Rel:      rel,
			LawBasis: map[string]string{},
		},
	}, nil
}

func (d fakeDatabase) Build(_ context.Context, req DatabaseRequest, _ func(context.Context, *pgx.Conn) error) error {
	if d.failure != nil {
		return d.failure
	}
	if err := os.WriteFile(req.DumpPath, []byte("synthetic dump"), 0600); err != nil {
		return err
	}
	return nil
}

type observingDatabase struct {
	fakeDatabase
	request DatabaseRequest
}

func (d *observingDatabase) Build(ctx context.Context, req DatabaseRequest, load func(context.Context, *pgx.Conn) error) error {
	d.request = req
	return d.fakeDatabase.Build(ctx, req, load)
}

func TestBuild_OwnershipUsesRequestedReleaseAndRealWorkRoot(t *testing.T) {
	work := fixture(t)
	target := filepath.Join(work, "nested/20990102")
	require.NoError(t, os.MkdirAll(target, 0700))
	require.NoError(t, os.Symlink(target, filepath.Join(work, "20990101")))
	database := &observingDatabase{}
	require.NoError(t, testDefaultRun(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, database))
	realWork, err := filepath.EvalSymlinks(work)
	require.NoError(t, err)
	require.Equal(t, realWork, database.request.WorkDir)
	require.Equal(t, "20990101", database.request.Rel)
	require.FileExists(t, filepath.Join(target, "build/frameworks.dump"))
}

func TestBuild_ManifestAndResume(t *testing.T) {
	work := fixture(t)
	var out bytes.Buffer
	require.NoError(t, testRun(context.Background(), "20990101", &out))
	base := filepath.Join(work, "20990101")
	rows := readRows[buildManifest](t, filepath.Join(base, "build/build.json"))
	require.Len(t, rows, 1)
	require.Equal(t, int64(14), rows[0].Dump.Size)
	require.Equal(t, digest([]byte("synthetic dump")), rows[0].Dump.SHA256)
	require.Equal(t, "build", rows[0].Recipe.Name)
	require.FileExists(t, filepath.Join(base, "evaluate/report.json"))
	frozen, err := readSnapshotParseInputs(base, parse.Default())
	require.NoError(t, err)
	inputs, err := stepInputs(base, "build", &frozen.manifestHash)
	require.NoError(t, err)
	require.Len(t, inputs, 5)
	require.NoError(t, testDefaultRun(context.Background(), "20990101", &out, fakeEmbedder{}, fakeDatabase{failure: errors.New("must skip database")}))
	require.Contains(t, out.String(), "build skipped")
	require.NoError(t, os.WriteFile(filepath.Join(base, "build/frameworks.dump"), []byte("corrupt"), 0600))
	require.ErrorContains(t, testRun(context.Background(), "20990101", &out), "build: output validation failed")
}

func TestBuild_RejectsHashConsistentInvalidSidecar(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	dir := filepath.Join(work, "20990101/build")
	rows := readRows[buildManifest](t, filepath.Join(dir, "build.json"))
	rows[0].Dump.Size++
	data, err := json.Marshal(rows[0])
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "build.json"), data, 0600))
	m := readRows[manifest](t, filepath.Join(dir, "manifest.json"))[0]
	m.Outputs, err = outputHashes(dir)
	require.NoError(t, err)
	data, err = json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0600))
	require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "build manifest mismatch")
}

func TestDatabaseInputs_RejectsUnknownAndDuplicateGaps(t *testing.T) {
	for _, kind := range []string{"unknown", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			work := fixture(t)
			require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
			base := filepath.Join(work, "20990101")
			rows := readRows[Gap](t, filepath.Join(base, "parse/gaps.jsonl"))
			if kind == "unknown" {
				rows[0].Kind = "unknown"
			} else {
				rows = append(rows, rows[0])
			}
			var data []byte
			for _, row := range rows {
				encoded, err := json.Marshal(row)
				require.NoError(t, err)
				data = append(data, append(encoded, '\n')...)
			}
			require.NoError(t, os.WriteFile(filepath.Join(base, "parse/gaps.jsonl"), data, 0600))
			_, err := readTestDatabaseInputs(base, parse.Default())
			require.Error(t, err)
		})
	}
}

func TestBuild_FailureIsPrivateAndRetryable(t *testing.T) {
	work := fixture(t)
	var out bytes.Buffer
	err := testDefaultRun(context.Background(), "20990101", &out, fakeEmbedder{}, fakeDatabase{failure: errors.New("synthetic licensed SQL value")})
	require.ErrorContains(t, err, "build")
	require.NotContains(t, err.Error()+out.String(), "licensed SQL value")
	require.NoDirExists(t, filepath.Join(work, "20990101/build"))
	require.NoError(t, testRun(context.Background(), "20990101", &out))
}

func TestGapPolicy_ClassAndBlocking(t *testing.T) {
	for _, tc := range []struct {
		kind, class    string
		free, licensed bool
	}{
		{"knowledge_stale", "public", false, false}, {"mapping_unresolved", "public", false, false}, {"mapping_dropped", "public", false, false},
		{"title_missing", "public", false, true}, {"ocr_blocked", "text", true, true},
		{"ocr_flagged", "text", false, false}, {"text_incomplete", "text", false, false},
		{"chunk_omission", "text", false, false}, {"embedding_input_too_long", "text", false, false},
		{"embedding_input_bytes_exceeded", "text", false, false},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			for access, want := range map[string]bool{"free": tc.free, "licensed": tc.licensed} {
				class, blocks, err := classifyGap(tc.kind, access)
				require.NoError(t, err)
				require.Equal(t, tc.class, class)
				require.Equal(t, want, blocks)
			}
		})
	}
	_, _, err := classifyGap("unknown", "licensed")
	require.Error(t, err)
	_, _, err = classifyGap("title_missing", "")
	require.Error(t, err)
}

func (d fakeDatabase) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	if req.InspectRestored != nil {
		if err := req.InspectRestored(ctx, nil); err != nil {
			return EvaluationResult{}, err
		}
	}
	return EvaluationResult{Restored: true, RetrievalRecipeStatus: "placeholder", CaseSets: map[string]CaseSetMetrics{}, Cases: []CaseResult{}, Gaps: []GapTotal{}}, nil
}

type finalPingFailureDatabase struct{ fakeDatabase }

func (d finalPingFailureDatabase) Build(ctx context.Context, req DatabaseRequest, load func(context.Context, *pgx.Conn) error) error {
	if err := d.fakeDatabase.Build(ctx, req, load); err != nil {
		return err
	}
	return errors.New("invented final ping failure")
}

func TestRun_BuildFailureAfterLastWriteDoesNotPublish(t *testing.T) {
	work := fixture(t)
	err := testDefaultRun(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, finalPingFailureDatabase{})
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(work, "20990101/build"))
}

func TestBuild_ResumeRefusesSchemaOneBuildDirectory(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	base := filepath.Join(work, "20990101")
	dir := filepath.Join(base, "build")
	const hashOne = "fd1def7ada68f465bf4e319cd03dd0769f51613d1b8807d2d532ee5cd93fea15"
	m := readRows[manifest](t, filepath.Join(dir, "manifest.json"))[0]
	m.Recipe.Parameters["schema_version"] = 1
	m.Recipe.Parameters["schema_sha256"] = hashOne
	bm := readRows[buildManifest](t, filepath.Join(dir, "build.json"))[0]
	bm.Recipe.Parameters["schema_version"] = 1
	bm.Recipe.Parameters["schema_sha256"] = hashOne
	bmData, err := json.Marshal(bm)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "build.json"), append(bmData, '\n'), 0600))
	m.Outputs, err = outputHashes(dir)
	require.NoError(t, err)
	mData, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), append(mData, '\n'), 0600))
	require.ErrorContains(t, testRun(context.Background(), "20990101", &bytes.Buffer{}), "build: inputs or recipe changed")
	require.ErrorContains(t, evaluateStep(context.Background(), base, t.TempDir(), DatabaseRequest{Rel: "20990101"}, fakeDatabase{}, testStepSnapshot(t, base, parse.Default())), "build manifest mismatch")
}
