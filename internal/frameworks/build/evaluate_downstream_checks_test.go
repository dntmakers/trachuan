package build

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func syntheticRestoredInspector(ctx context.Context, _ *pgx.Conn, data databaseInputs, built buildManifest, buildIDBytes, buildChBytes []byte, previous *downstream.Identity, binding *buildDownstreamPrevious, rel string) (restoredInspection, error) {
	projected, err := syntheticDownstreamProjector(ctx, nil, rel, data.parserTable)
	if err != nil {
		return restoredInspection{}, err
	}
	downResult, idBytes, chBytes, err := verifyEvaluatedDownstream(projected, previous, binding, built, buildIDBytes, buildChBytes)
	if err != nil {
		return restoredInspection{}, err
	}
	evidenceCount := 0
	for _, e := range data.edges {
		if e.Evidence != nil {
			evidenceCount++
		}
	}
	return restoredInspection{
		edges: RestoredEdgesResult{
			EdgeCount:     len(data.edges),
			EvidenceCount: evidenceCount,
			LawBasisCount: len(data.lawReleases),
			Pass:          true,
		},
		downstream:    downResult,
		identityBytes: idBytes,
		changesBytes:  chBytes,
	}, nil
}

func TestVerifyEvaluatedDownstream_PassAndRefusals(t *testing.T) {
	id := downstream.Identity{
		Header: downstream.IdentityHeader{Version: 1, Rel: "20990102", LawBasis: map[string]string{}},
	}
	prev := downstream.Identity{
		Header: downstream.IdentityHeader{Version: 1, Rel: "20990101", LawBasis: map[string]string{}},
	}
	var prevBuf bytes.Buffer
	require.NoError(t, downstream.WriteIdentity(&prevBuf, prev))
	binding := &buildDownstreamPrevious{
		Rel:            "20990101",
		ManifestSHA256: strings.Repeat("a", 64),
		IdentitySHA256: digest(prevBuf.Bytes()),
	}
	idBytes, chBytes, err := encodeDownstreamFiles(&prev, binding, id)
	require.NoError(t, err)

	built := buildManifest{
		Downstream: &buildDownstream{
			Version:        1,
			IdentitySHA256: digest(idBytes),
			ChangesSHA256:  digest(chBytes),
			Previous:       binding,
		},
	}

	got, gotID, gotCh, err := verifyEvaluatedDownstream(id, &prev, binding, built, idBytes, chBytes)
	require.NoError(t, err)
	require.True(t, got.Pass)
	require.Equal(t, digest(idBytes), got.IdentitySHA256)
	require.Equal(t, digest(chBytes), got.ChangesSHA256)
	require.Equal(t, binding, got.Previous)
	require.Equal(t, idBytes, gotID)
	require.Equal(t, chBytes, gotCh)

	t.Run("downstream version mismatch", func(t *testing.T) {
		bad := built
		bad.Downstream = &buildDownstream{
			Version:        2,
			IdentitySHA256: digest(idBytes),
			ChangesSHA256:  digest(chBytes),
			Previous:       binding,
		}
		_, _, _, checkErr := verifyEvaluatedDownstream(id, &prev, binding, bad, idBytes, chBytes)
		require.ErrorContains(t, checkErr, "evaluated downstream version mismatch")
	})

	t.Run("tampered identity bytes", func(t *testing.T) {
		marker := "SECRET_IDENTITY_MARKER_11"
		tampered := append(slices.Clone(idBytes), []byte(marker)...)
		_, _, _, checkErr := verifyEvaluatedDownstream(id, &prev, binding, built, tampered, chBytes)
		require.ErrorContains(t, checkErr, "evaluated downstream identity mismatch")
		require.NotContains(t, checkErr.Error(), marker)
	})

	t.Run("tampered changes bytes", func(t *testing.T) {
		marker := "SECRET_CHANGES_MARKER_22"
		tampered := append(slices.Clone(chBytes), []byte(marker)...)
		_, _, _, checkErr := verifyEvaluatedDownstream(id, &prev, binding, built, idBytes, tampered)
		require.ErrorContains(t, checkErr, "evaluated downstream changes mismatch")
		require.NotContains(t, checkErr.Error(), marker)
	})

	t.Run("mismatched previous nil vs non-nil", func(t *testing.T) {
		bad := built
		bad.Downstream = &buildDownstream{
			Version:        1,
			IdentitySHA256: digest(idBytes),
			ChangesSHA256:  digest(chBytes),
			Previous:       nil,
		}
		_, _, _, checkErr := verifyEvaluatedDownstream(id, &prev, binding, bad, idBytes, chBytes)
		require.ErrorContains(t, checkErr, "evaluated downstream previous mismatch")
		require.NotContains(t, checkErr.Error(), binding.Rel)
		require.NotContains(t, checkErr.Error(), binding.ManifestSHA256)
	})

	for _, tc := range []struct {
		name     string
		previous DownstreamPrevious
		leak     string
	}{
		{
			name:     "mismatched previous rel",
			previous: DownstreamPrevious{Rel: "20990103", ManifestSHA256: binding.ManifestSHA256, IdentitySHA256: binding.IdentitySHA256},
			leak:     "20990103",
		},
		{
			name:     "mismatched previous manifest_sha256",
			previous: DownstreamPrevious{Rel: binding.Rel, ManifestSHA256: strings.Repeat("b", 64), IdentitySHA256: binding.IdentitySHA256},
			leak:     strings.Repeat("b", 64),
		},
		{
			name:     "mismatched previous identity_sha256",
			previous: DownstreamPrevious{Rel: binding.Rel, ManifestSHA256: binding.ManifestSHA256, IdentitySHA256: strings.Repeat("c", 64)},
			leak:     strings.Repeat("c", 64),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := built
			prevCopy := tc.previous
			bad.Downstream = &buildDownstream{
				Version:        1,
				IdentitySHA256: digest(idBytes),
				ChangesSHA256:  digest(chBytes),
				Previous:       &prevCopy,
			}
			_, _, _, checkErr := verifyEvaluatedDownstream(id, &prev, binding, bad, idBytes, chBytes)
			require.ErrorContains(t, checkErr, "evaluated downstream previous mismatch")
			require.NotContains(t, checkErr.Error(), tc.leak)
			require.NotContains(t, checkErr.Error(), binding.ManifestSHA256)
		})
	}

	t.Run("checkDownstreamBinding returns static evaluation error", func(t *testing.T) {
		badBinding := &buildDownstreamPrevious{
			Rel:            "20990101",
			ManifestSHA256: "not-a-hex-digest",
			IdentitySHA256: digest(prevBuf.Bytes()),
		}
		badBuilt := built
		badBuilt.Downstream = &buildDownstream{
			Version:        1,
			IdentitySHA256: digest(idBytes),
			ChangesSHA256:  digest(chBytes),
			Previous:       badBinding,
		}
		_, _, _, checkErr := verifyEvaluatedDownstream(id, &prev, badBinding, badBuilt, idBytes, chBytes)
		var staticErr *StaticEvaluationError
		require.ErrorAs(t, checkErr, &staticErr)
		require.ErrorContains(t, checkErr, "invalid downstream previous manifest digest")
		require.NotContains(t, checkErr.Error(), "not-a-hex-digest")
	})
}

type skippingInspectEvaluator struct{ fakeDatabase }

func (skippingInspectEvaluator) Evaluate(context.Context, EvaluationRequest) (EvaluationResult, error) {
	return EvaluationResult{Restored: true, RetrievalRecipeStatus: "placeholder", CaseSets: map[string]CaseSetMetrics{}, Cases: []CaseResult{}, Gaps: []GapTotal{}}, nil
}

type hiddenErrorEvaluator struct{ fakeDatabase }

func (hiddenErrorEvaluator) Evaluate(context.Context, EvaluationRequest) (EvaluationResult, error) {
	return EvaluationResult{}, errors.New("SENSITIVE_EVALUATE_ERROR_99")
}

type doubleInspectFailSecondEvaluator struct{ fakeDatabase }

func (doubleInspectFailSecondEvaluator) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	if err := req.InspectRestored(ctx, nil); err != nil {
		return EvaluationResult{}, err
	}
	_ = req.InspectRestored(ctx, nil)
	return EvaluationResult{Restored: true, RetrievalRecipeStatus: "placeholder", CaseSets: map[string]CaseSetMetrics{}, Cases: []CaseResult{}, Gaps: []GapTotal{}}, nil
}

func TestEvaluateStep_FailClosedCallbackAndHiding(t *testing.T) {
	t.Run("fails closed without seam when callback skipped", func(t *testing.T) {
		work := fixture(t)
		opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, projectDownstream: syntheticDownstreamProjector}
		err := testRunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, skippingInspectEvaluator{}, opts)
		require.ErrorIs(t, err, ErrRestoredNotInspected)
		require.NoDirExists(t, filepath.Join(work, "20990101", "evaluate"))
		_, statErr := os.Stat(filepath.Join(work, "20990101", "build", "build.json"))
		require.NoError(t, statErr)
	})

	t.Run("fails closed even with seam when callback skipped", func(t *testing.T) {
		work := builtFixture(t)
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			projectDownstream: syntheticDownstreamProjector,
			inspectRestored:   syntheticRestoredInspector,
		}
		err := testRunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, skippingInspectEvaluator{}, opts)
		require.ErrorIs(t, err, ErrRestoredNotInspected)
		require.NoDirExists(t, filepath.Join(work, "20990101", "evaluate"))
	})

	t.Run("resets inspection result on repeat callback failure", func(t *testing.T) {
		work := builtFixture(t)
		calls := 0
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			projectDownstream: syntheticDownstreamProjector,
			inspectRestored: func(ctx context.Context, conn *pgx.Conn, data databaseInputs, built buildManifest, buildIDBytes, buildChBytes []byte, previous *downstream.Identity, binding *buildDownstreamPrevious, rel string) (restoredInspection, error) {
				calls++
				if calls == 2 {
					return restoredInspection{}, staticEvaluationError("restored edges extra key")
				}
				return syntheticRestoredInspector(ctx, conn, data, built, buildIDBytes, buildChBytes, previous, binding, rel)
			},
		}
		err := testRunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, doubleInspectFailSecondEvaluator{}, opts)
		require.Equal(t, 2, calls)
		require.ErrorIs(t, err, ErrRestoredNotInspected)
		require.NoDirExists(t, filepath.Join(work, "20990101", "evaluate"))
	})

	t.Run("refuses edges pass false from inspector", func(t *testing.T) {
		work := builtFixture(t)
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			projectDownstream: syntheticDownstreamProjector,
			inspectRestored: func(ctx context.Context, conn *pgx.Conn, data databaseInputs, built buildManifest, buildIDBytes, buildChBytes []byte, previous *downstream.Identity, binding *buildDownstreamPrevious, rel string) (restoredInspection, error) {
				res, err := syntheticRestoredInspector(ctx, conn, data, built, buildIDBytes, buildChBytes, previous, binding, rel)
				res.edges.Pass = false
				return res, err
			},
		}
		err := testRunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
		require.ErrorContains(t, err, "restored edges check failed")
		require.NoDirExists(t, filepath.Join(work, "20990101", "evaluate"))
	})

	t.Run("refuses downstream pass false from inspector", func(t *testing.T) {
		work := builtFixture(t)
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			projectDownstream: syntheticDownstreamProjector,
			inspectRestored: func(ctx context.Context, conn *pgx.Conn, data databaseInputs, built buildManifest, buildIDBytes, buildChBytes []byte, previous *downstream.Identity, binding *buildDownstreamPrevious, rel string) (restoredInspection, error) {
				res, err := syntheticRestoredInspector(ctx, conn, data, built, buildIDBytes, buildChBytes, previous, binding, rel)
				res.downstream.Pass = false
				return res, err
			},
		}
		err := testRunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
		require.ErrorContains(t, err, "evaluated downstream check failed")
		require.NoDirExists(t, filepath.Join(work, "20990101", "evaluate"))
	})

	t.Run("nil connection reaching real inspector returns hidden evaluate database error", func(t *testing.T) {
		work := builtFixture(t)
		opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, projectDownstream: syntheticDownstreamProjector}
		err := testRunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
		require.Error(t, err)
		require.ErrorContains(t, err, "evaluate database")
		require.NotContains(t, err.Error(), "database connection unavailable")
		require.NoDirExists(t, filepath.Join(work, "20990101", "evaluate"))
	})

	t.Run("hides non-static error from Evaluate", func(t *testing.T) {
		work := builtFixture(t)
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			projectDownstream: syntheticDownstreamProjector,
			inspectRestored:   syntheticRestoredInspector,
		}
		err := testRunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, hiddenErrorEvaluator{}, opts)
		require.Error(t, err)
		require.ErrorContains(t, err, "evaluate database")
		require.NotContains(t, err.Error(), "SENSITIVE_EVALUATE_ERROR_99")
		require.NoDirExists(t, filepath.Join(work, "20990101", "evaluate"))
	})

	t.Run("hides non-static error from inspect callback", func(t *testing.T) {
		work := builtFixture(t)
		secret := "SENSITIVE_DRIVER_LEAK_42"
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			projectDownstream: syntheticDownstreamProjector,
			inspectRestored: func(context.Context, *pgx.Conn, databaseInputs, buildManifest, []byte, []byte, *downstream.Identity, *buildDownstreamPrevious, string) (restoredInspection, error) {
				return restoredInspection{}, errors.New(secret)
			},
		}
		err := testRunWithOptions(context.Background(), "20990101", &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
		require.Error(t, err)
		require.ErrorContains(t, err, "evaluate database")
		require.NotContains(t, err.Error(), secret)
		require.NoDirExists(t, filepath.Join(work, "20990101", "evaluate"))
	})
}
