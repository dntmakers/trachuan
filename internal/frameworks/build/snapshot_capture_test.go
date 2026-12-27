package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

type fakeCapture struct {
	calls         int
	failure       error
	registry      []byte
	verifyCalls   int
	verifyFailure error
	verifySwap    bool
	selection     []byte
	verifyReal    func(string, *registry.Registry, map[string]string, int) error
	validateTable bool
	gateCalls     int
	gateDecisions map[OCREditionKey]OCRGateDecision
	gateWaivers   []byte
	gateApprovals []byte
	approvedBy    []byte
	gateSelection int
	request       OCRCaptureRequest
	verifyVersion int
	extraPath     string
	extraData     []byte
	limits        func(string) (int64, bool)
}

func (f *fakeCapture) MemberLimit(path string) (int64, bool) {
	if f.limits != nil {
		return f.limits(path)
	}
	if path == "ocr/selection.jsonl" || path == "ocr/evidence" {
		return 1 << 20, true
	}
	return 0, false
}

func (f *fakeCapture) Gate(_ string, _ *registry.Registry, _ map[string]string, waivers, approvals []byte, selection int) (map[OCREditionKey]OCRGateDecision, error) {
	f.gateCalls++
	f.gateWaivers = bytes.Clone(waivers)
	f.gateApprovals = approvals
	f.gateSelection = selection
	if f.approvedBy != nil && !bytes.Equal(approvals, f.approvedBy) {
		blocked := map[OCREditionKey]OCRGateDecision{}
		for key := range f.gateDecisions {
			blocked[key] = OCRGateDecision{}
		}
		return blocked, nil
	}
	return f.gateDecisions, nil
}

func (f *fakeCapture) Verify(root string, reg *registry.Registry, bound map[string]string, selection int) error {
	f.verifyCalls++
	f.verifyVersion = selection
	if f.verifySwap {
		if err := os.WriteFile(filepath.Join(root, "ocr", "selection.jsonl"), nil, 0600); err != nil {
			return err
		}
		if f.verifyReal != nil {
			return f.verifyReal(root, reg, bound, selection)
		}
		data, err := os.ReadFile(filepath.Join(root, "ocr", "selection.jsonl"))
		if err != nil {
			return err
		}
		if digest(data) != bound["ocr/selection.jsonl"] {
			return errors.New("selection digest mismatch")
		}
	}
	return f.verifyFailure
}

func (f *fakeCapture) Capture(_ context.Context, request OCRCaptureRequest) ([]CapturedFile, error) {
	raw, table, dir := request.Registry, request.Table, request.Output
	f.request = request
	f.calls++
	if f.validateTable {
		if _, err := registry.ParseWithTable(bytes.NewReader(raw), table); err != nil {
			return nil, err
		}
	}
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
	if err := os.WriteFile(path, f.selection, 0600); err != nil {
		return nil, err
	}
	extraPath, extra := "ocr/evidence", []byte("synthetic")
	if f.extraPath != "" {
		extraPath, extra = f.extraPath, f.extraData
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, extraPath)), 0700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, extraPath), extra, 0600); err != nil {
		return nil, err
	}
	return []CapturedFile{{Path: "ocr/selection.jsonl", Size: int64(len(f.selection)), SHA256: digest(f.selection)}, {Path: extraPath, Size: int64(len(extra)), SHA256: digest(extra)}}, nil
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
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: capture, recipePair: tc.pair}
			err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, opts)
			require.Equal(t, tc.calls, capture.calls)
			if tc.failure {
				require.Error(t, err)
				require.NoDirExists(t, filepath.Join(base, "snapshot"))
				return
			}
			require.NoError(t, err)
			err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, opts)
			require.NoError(t, err)
			if tc.pair.snapshot == 3 {
				require.Equal(t, 1, capture.verifyCalls)
				capture.verifyFailure = errors.New("integrity")
				err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, opts)
				require.ErrorContains(t, err, "integrity")
			} else {
				require.Zero(t, capture.verifyCalls)
			}
			frozen, err := readSnapshotParseInputs(base, parse.Default())
			require.NoError(t, err)
			require.Equal(t, tc.pair.snapshot, frozen.manifest.Recipe.Version)
			if tc.pair.snapshot == 3 {
				require.Equal(t, json.Number("1"), frozen.manifest.Recipe.Parameters["ocr_selection"])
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

func TestSnapshotCapture_SelectionSwapAfterManifestCheck(t *testing.T) {
	SelectionSwapWithVerifierForTest(t, nil)
}

func SelectionSwapWithVerifierForTest(t *testing.T, verify func(string, *registry.Registry, map[string]string, int) error) {
	t.Helper()
	work := fixture(t)
	source, _, err := prepare()
	require.NoError(t, err)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	capture := &fakeCapture{verifyReal: verify, selection: []byte("synthetic original\n")}
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: capture, recipePair: recipePair{3, 6}}
	err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, opts)
	require.NoError(t, err)
	capture.verifySwap = true
	err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, opts)
	require.ErrorContains(t, err, "digest mismatch")
	require.Equal(t, 1, capture.verifyCalls)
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
	err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, RunOptions{ParserTable: parse.Default(), OCRCapture: capture, recipePair: recipePair{3, 6}})
	require.ErrorIs(t, err, renderErr)
	require.Equal(t, 1, capture.calls)
	require.NoDirExists(t, filepath.Join(base, "snapshot"))
}

func TestSnapshotWaiverSizeBound(t *testing.T) {
	for _, size := range []int{16 * 1024 * 1024, 16*1024*1024 + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			work := fixture(t)
			source, _, err := prepare()
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "ocr-waivers.yaml"), bytes.Repeat([]byte(" "), size), 0600))
			out := filepath.Join(work, "snapshot-bound")
			require.NoError(t, os.Mkdir(out, 0700))
			out, err = checkedDir(out)
			require.NoError(t, err)
			_, err = snapshotWithCapture(context.Background(), out, source, work, parse.Default(), newStagedOutputs(out), recipePair{3, 6}, &fakeCapture{}, nil)
			if size > 16*1024*1024 {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestNewRunRecipePairUsesOCRAndTextBlocks(t *testing.T) {
	require.Equal(t, recipePair{snapshot: 4, parse: 8}, newRunRecipePair())
}

func testEnvConfig(sourceDir, work string) (Config, error) {
	cfg, err := ConfigFromEnv()
	if err != nil {
		return Config{}, err
	}
	if sourceDir != "" {
		cfg.SourceDir = sourceDir
	}
	if work != "" {
		cfg.WorkDir = work
	}
	if cfg.TempDir == "" && cfg.WorkDir != "" {
		if checkedWork, cwErr := checkedDir(cfg.WorkDir); cwErr == nil {
			cfg.WorkDir = checkedWork
			cfg.TempDir = filepath.Join(checkedWork, "tmp")
		}
	}
	return cfg, nil
}

func withTestConfig(opts RunOptions) RunOptions {
	if opts.Config.IsZero() {
		if cfg, err := ConfigFromEnv(); err == nil {
			opts.Config = cfg
		}
	}
	return opts
}

func testRunStep(ctx context.Context, base, step string, request DatabaseRequest, source string, out io.Writer, embedder Embedder, database Database, options RunOptions, calibration ...CalibrationOpener) error {
	if options.Config.IsZero() {
		cfg, err := testEnvConfig(source, request.WorkDir)
		if err != nil {
			return err
		}
		options.Config = cfg
	}
	return runStep(ctx, base, step, request, source, out, embedder, database, options, calibration...)
}

func testRunWithOptions(ctx context.Context, rel string, out io.Writer, embedder Embedder, database Database, options RunOptions, calibration ...CalibrationOpener) error {
	return RunWithOptions(ctx, rel, out, embedder, database, withTestConfig(options), calibration...)
}

func testCheckLinks(ctx context.Context, out io.Writer, options RunOptions) error {
	return CheckLinks(ctx, out, withTestConfig(options))
}

func testDraftLinks(ctx context.Context, draftsPath string, out, errOut io.Writer, options RunOptions) error {
	return DraftLinks(ctx, draftsPath, out, errOut, withTestConfig(options))
}

func snapshotWithCapture(ctx context.Context, dir, sourceDir, work string, table parse.Table, stage *stagedOutputs, pair recipePair, capture OCRCapture, count func(context.Context, []byte) (int, error)) (map[string]*string, error) {
	cfg, err := testEnvConfig(sourceDir, work)
	if err != nil {
		return nil, err
	}
	data, err := readFile(cfg.RegistryPath)
	if err != nil {
		return nil, err
	}
	return snapshotWithConfig(ctx, dir, cfg, "", table, stage, pair, capture, count, data, nil, false, nil, lawRunOptions{})
}

func snapshotWithRegistry(ctx context.Context, dir, sourceDir, work string, table parse.Table, stage *stagedOutputs, pair recipePair, capture OCRCapture, count func(context.Context, []byte) (int, error), data []byte) (map[string]*string, error) {
	cfg, err := testEnvConfig(sourceDir, work)
	if err != nil {
		return nil, err
	}
	return snapshotWithConfig(ctx, dir, cfg, "", table, stage, pair, capture, count, data, nil, false, nil, lawRunOptions{})
}

func titleSources(ctx context.Context, extractor PDFExtractor, table parse.Table, gate LocalOCRGate) (*titleCatalog, string, error) {
	cfg, err := ConfigFromEnv()
	if err != nil {
		return nil, "", err
	}
	return titleSourcesWithConfig(ctx, cfg, extractor, table, gate)
}

func snapshotWithStage(ctx context.Context, dir, source string, table parse.Table, stage *stagedOutputs) (map[string]*string, error) {
	return snapshotWithCapture(ctx, dir, source, "", table, stage, recipePair{2, 5}, nil, nil)
}

func snapshot(ctx context.Context, dir, source string) (map[string]*string, error) {
	return snapshotWithStage(ctx, dir, source, parse.Default(), nil)
}

func legacySnapshotRecipe() recipe {
	r := stepRecipe("snapshot")
	r.Version = 2
	return r
}

func TestNewSnapshotRequiresOCRCapture(t *testing.T) {
	work := fixture(t)
	source, _, err := prepare()
	require.NoError(t, err)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work}, source, &bytes.Buffer{}, nil, nil, RunOptions{ParserTable: parse.Default()})
	require.ErrorContains(t, err, "OCR capture unavailable")
	require.NoDirExists(t, filepath.Join(base, "snapshot"))
}

func TestSnapshotLoad_RejectsOversizedSealedWaiver(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "trachuan"), 0700))
	data := bytes.Repeat([]byte(" "), 16*1024*1024+1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "trachuan", "ocr-waivers.yaml"), data, 0600))
	frozen := &snapshotParseInputs{dir: dir, manifest: manifest{Recipe: recipe{Version: 3}}, registry: &registry.Registry{}, outputs: map[string]string{"trachuan/ocr-waivers.yaml": digest(data)}, files: map[string][]byte{}, hashes: map[string]string{}, loaded: map[string]bool{}}
	require.Error(t, frozen.loadParseInputs())
}
