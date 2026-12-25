//go:build integration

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
	"github.com/stretchr/testify/require"
)

func TestBuildDownstream_BootstrapWritesIdentityChangesAndResumes(t *testing.T) {
	work := fixture(t)
	ctx := context.Background()
	conn := frameworkDB(t)
	var out bytes.Buffer
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}
	require.NoError(t, testRunWithOptions(ctx, "20990101", &out, fakeEmbedder{}, sourceTestDatabase{conn: conn}, opts))
	require.Contains(t, out.String(), "build complete")

	dir := filepath.Join(work, "20990101", "build")
	idPath := filepath.Join(dir, "identity.jsonl")
	chPath := filepath.Join(dir, "changes.jsonl")

	for _, path := range []string{idPath, chPath} {
		info, err := os.Lstat(path)
		require.NoError(t, err, path)
		require.True(t, info.Mode().IsRegular(), path)
		require.Equal(t, os.FileMode(0600), info.Mode().Perm(), path)
	}

	idBytes, err := os.ReadFile(idPath)
	require.NoError(t, err)
	chBytes, err := os.ReadFile(chPath)
	require.NoError(t, err)

	rawBuild, err := os.ReadFile(filepath.Join(dir, "build.json"))
	require.NoError(t, err)
	var rawMap map[string]any
	require.NoError(t, json.Unmarshal(rawBuild, &rawMap))
	downMap, ok := rawMap["downstream"].(map[string]any)
	require.True(t, ok)
	require.Len(t, downMap, 4)
	require.EqualValues(t, 1, downMap["version"])
	require.Equal(t, digest(idBytes), downMap["identity_sha256"])
	require.Equal(t, digest(chBytes), downMap["changes_sha256"])
	prevVal, hasPrev := downMap["previous"]
	require.True(t, hasPrev)
	require.Nil(t, prevVal)

	bm, err := decodeBuildManifest(rawBuild)
	require.NoError(t, err)
	require.NotNil(t, bm.Downstream)
	require.Equal(t, digest(idBytes), bm.Downstream.IdentitySHA256)
	require.Equal(t, digest(chBytes), bm.Downstream.ChangesSHA256)
	require.Nil(t, bm.Downstream.Previous)

	stepM := readRows[manifest](t, filepath.Join(dir, "manifest.json"))[0]
	require.Equal(t, digest(idBytes), stepM.Outputs["identity.jsonl"])
	require.Equal(t, digest(chBytes), stepM.Outputs["changes.jsonl"])

	parsedID, err := downstream.ReadIdentity(bytes.NewReader(idBytes))
	require.NoError(t, err)
	require.Equal(t, "20990101", parsedID.Header.Rel)
	require.Len(t, parsedID.Versions, 2)
	require.Len(t, parsedID.Controls, 6)
	for _, c := range parsedID.Controls {
		if c.ID.Code == "fw-alpha" {
			require.Nil(t, c.Text)
		} else {
			require.NotNil(t, c.Text)
		}
	}

	parsedCh, err := downstream.ReadChanges(bytes.NewReader(chBytes))
	require.NoError(t, err)
	require.Equal(t, "20990101", parsedCh.Header.Rel)
	require.True(t, parsedCh.Header.Baseline)
	require.Nil(t, parsedCh.Header.Previous)
	require.Empty(t, parsedCh.Records)

	out.Reset()
	require.NoError(t, testRunWithOptions(ctx, "20990101", &out, fakeEmbedder{}, fakeDatabase{failure: errors.New("must skip build")}, opts))
	require.Contains(t, out.String(), "build skipped")

	require.NoError(t, os.WriteFile(idPath, append(bytes.Clone(idBytes), '\n'), 0600))
	err = testRunWithOptions(ctx, "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{failure: errors.New("must refuse before build")}, opts)
	require.ErrorContains(t, err, "build: output validation failed")
}

func TestBuildDownstream_WithFrozenPredecessorComparesAndBinds(t *testing.T) {
	fixture(t)
	source, checkedWork, err := prepare()
	require.NoError(t, err)
	pred := stagePredecessor(t, source, checkedWork, "20990101")
	verifiedManifest := []byte(`{"rel":"20990101","verified":"manifest-bytes"}`)
	verifiedBundle := []byte(`{"verified":"bundle-bytes"}`)
	calls := 0
	m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
	opts := RunOptions{
		ParserTable:       parse.Default(),
		OCRCapture:        &fakeCapture{},
		verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, verifiedManifest, verifiedBundle, &calls),
	}

	ctx := context.Background()
	conn := frameworkDB(t)
	require.NoError(t, testRunWithOptions(ctx, "20990102", &bytes.Buffer{}, fakeEmbedder{}, sourceTestDatabase{conn: conn}, opts))
	require.Equal(t, 1, calls)

	dir := filepath.Join(checkedWork, "20990102", "build")
	idBytes, err := os.ReadFile(filepath.Join(dir, "identity.jsonl"))
	require.NoError(t, err)
	chBytes, err := os.ReadFile(filepath.Join(dir, "changes.jsonl"))
	require.NoError(t, err)
	rawBuild, err := os.ReadFile(filepath.Join(dir, "build.json"))
	require.NoError(t, err)

	bm, err := decodeBuildManifest(rawBuild)
	require.NoError(t, err)
	require.NotNil(t, bm.Downstream)
	require.Equal(t, 1, bm.Downstream.Version)
	require.Equal(t, digest(idBytes), bm.Downstream.IdentitySHA256)
	require.Equal(t, digest(chBytes), bm.Downstream.ChangesSHA256)
	require.Equal(t, &buildDownstreamPrevious{
		Rel:            "20990101",
		ManifestSHA256: digest(verifiedManifest),
		IdentitySHA256: digest(pred.identity),
	}, bm.Downstream.Previous)

	parsedCh, err := downstream.ReadChanges(bytes.NewReader(chBytes))
	require.NoError(t, err)
	require.Equal(t, "20990102", parsedCh.Header.Rel)
	require.False(t, parsedCh.Header.Baseline)
	require.Equal(t, &downstream.PreviousRelease{
		Rel:            "20990101",
		IdentitySHA256: digest(pred.identity),
	}, parsedCh.Header.Previous)
	require.NotEmpty(t, parsedCh.Records)
}

func TestBuildDownstream_RefusesTamperedFrozenPredecessorIdentity(t *testing.T) {
	fixture(t)
	source, checkedWork, err := prepare()
	require.NoError(t, err)
	pred := stagePredecessor(t, source, checkedWork, "20990101")
	calls := 0
	m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
	opts := RunOptions{
		ParserTable:       parse.Default(),
		OCRCapture:        &fakeCapture{},
		verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, nil, nil, &calls),
	}

	ctx := context.Background()
	base := filepath.Join(checkedWork, "20990102")
	require.NoError(t, os.MkdirAll(base, 0700))
	request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990102"}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
		require.NoError(t, testRunStep(ctx, base, step, request, source, &bytes.Buffer{}, fakeEmbedder{}, nil, opts), step)
	}

	secretMarker := "SENSITIVE_PRIVATE_CONTROL_TEXT_42"
	tampered := []byte(`{"kind":"header","version":1,"rel":"20990101","law_basis":{},"marker":"` + secretMarker + `"}` + "\n")
	require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "trachuan", "previous-identity.jsonl"), tampered, 0600))

	conn := frameworkDB(t)
	err = testRunStep(ctx, base, "build", request, source, &bytes.Buffer{}, fakeEmbedder{}, sourceTestDatabase{conn: conn}, opts)
	require.ErrorContains(t, err, "snapshot input changed")
	require.NotContains(t, err.Error(), secretMarker)
	require.NoDirExists(t, filepath.Join(base, "build"))
}
