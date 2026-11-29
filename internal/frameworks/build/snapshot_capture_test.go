package build

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

type fakeCapture struct {
	calls         int
	failure       error
	registry      []byte
	verifyCalls   int
	verifyFailure error
}

func (f *fakeCapture) Verify(_ string, _ *registry.Registry) error {
	f.verifyCalls++
	return f.verifyFailure
}

func (f *fakeCapture) Capture(_ context.Context, raw []byte, _, dir string, _ func(context.Context, []byte) (int, error)) ([]CapturedFile, error) {
	f.calls++
	f.registry = bytes.Clone(raw)
	if f.failure != nil {
		return nil, f.failure
	}
	if len(raw) == 0 {
		return nil, errors.New("registry missing")
	}
	path := filepath.Join(dir, "ocr", "selection.jsonl")
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		return nil, err
	}
	extra := []byte("synthetic")
	if err := os.WriteFile(filepath.Join(dir, "ocr", "evidence"), extra, 0600); err != nil {
		return nil, err
	}
	return []CapturedFile{{Path: "ocr/selection.jsonl", Size: 0, SHA256: digest(nil)}, {Path: "ocr/evidence", Size: int64(len(extra)), SHA256: digest(extra)}}, nil
}

func TestSnapshotCapture_VersionsAndFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pair    recipePair
		failure bool
		calls   int
	}{
		{"version two", recipePair{2, 5}, false, 0},
		{"version three", recipePair{3, 6}, false, 1},
		{"capture failure", recipePair{3, 6}, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			source, _, err := prepare()
			require.NoError(t, err)
			base := filepath.Join(work, "20990101")
			require.NoError(t, os.MkdirAll(base, 0700))
			base, err = checkedDir(base)
			require.NoError(t, err)
			capture := &fakeCapture{}
			if tc.failure {
				capture.failure = errors.New("capture failure")
			}
			opts := RunOptions{OCRCapture: capture, recipePair: tc.pair}
			err = runStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, opts)
			require.Equal(t, tc.calls, capture.calls)
			if tc.failure {
				require.Error(t, err)
				require.NoDirExists(t, filepath.Join(base, "snapshot"))
				return
			}
			require.NoError(t, err)
			err = runStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, opts)
			require.NoError(t, err)
			if tc.pair.snapshot == 3 {
				require.Equal(t, 1, capture.verifyCalls)
				capture.verifyFailure = errors.New("integrity")
				err = runStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, opts)
				require.ErrorContains(t, err, "integrity")
			} else {
				require.Zero(t, capture.verifyCalls)
			}
			frozen, err := readSnapshotParseInputs(base, nil)
			require.NoError(t, err)
			require.Equal(t, tc.pair.snapshot, frozen.manifest.Recipe.Version)
			if tc.pair.snapshot == 3 {
				require.Equal(t, float64(1), frozen.manifest.Recipe.Parameters["ocr_selection"])
				require.Equal(t, digest(nil), frozen.manifest.Outputs["ocr/selection.jsonl"])
				require.Equal(t, digest([]byte("synthetic")), frozen.manifest.Outputs["ocr/evidence"])
				registryBytes, readErr := os.ReadFile(filepath.Join(base, "snapshot", "sources", "frameworks.yaml"))
				require.NoError(t, readErr)
				require.Equal(t, registryBytes, capture.registry)
				inputs, err := snapshotInputsFrozen(frozen)
				require.NoError(t, err)
				require.NoError(t, validateFrozenSnapshot(frozen, stepRecipe("snapshot"), inputs))
			}
		})
	}
}

func TestSnapshotCapture_RenderFailureDoesNotPublish(t *testing.T) {
	work := fixture(t)
	source, _, err := prepare()
	require.NoError(t, err)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	renderErr := errors.New("render OCR PDF failed")
	capture := &fakeCapture{failure: renderErr}
	err = runStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, RunOptions{OCRCapture: capture, recipePair: recipePair{3, 6}})
	require.ErrorIs(t, err, renderErr)
	require.Equal(t, 1, capture.calls)
	require.NoDirExists(t, filepath.Join(base, "snapshot"))
}
