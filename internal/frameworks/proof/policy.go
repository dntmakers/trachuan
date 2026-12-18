//go:build frameworksproof

package proof

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval"
)

const (
	maxBaselineBytes       = 1 << 20
	maxManifestBytes       = 16 << 20
	maxFreezeManifestBytes = 16 << 20
	maxFixtureBytes        = 64 << 20
)

type Pool struct {
	Name     string
	Baseline string
	Trial    string
}

type Rules struct {
	Version       int               `json:"version"`
	Callers       []string          `json:"callers"`
	Modes         []string          `json:"modes"`
	NegativeModes []string          `json:"negative_modes"`
	ReleaseModes  map[string]string `json:"release_modes"`
	Limit         int               `json:"limit"`
	Comparisons   []string          `json:"comparisons"`
	RequiredGates []string          `json:"required_gates"`
}

func PolicyRules() Rules {
	return Rules{
		Version:       1,
		Callers:       []string{"free-only", "full"},
		Modes:         []string{"open", "filtered"},
		NegativeModes: []string{"open"},
		ReleaseModes: map[string]string{
			"baseline": build.ProofBaselineMode,
			"trial":    build.ProofTrialMode,
		},
		Limit: 8,
		Comparisons: []string{
			"signed_to_trial",
			"trial_inclusion",
			"local_baseline_to_trial",
		},
		RequiredGates: []string{
			"calibrations",
			"comparisons",
			"downstream",
			"floors",
			"free_only_parity",
			"growth",
			"holdout",
			"invariant",
			"quality_pass",
			"replay",
			"restored_edges",
			"retention",
			"trace",
		},
	}
}

type Env struct {
	Config     build.Config
	Work       string
	ID         string
	Executable string
	Table      parse.Table
	PDFRuntime build.PDFRuntime
	OCRCapture build.OCRCapture
	Verify     build.PairVerifier
	Fixtures   fs.FS
	denseFn    func() retrieval.DenseRecipe
	rulesFn    func() Rules
}

func DefaultEnv(ctx context.Context, cfg build.Config, id string) (Env, error) {
	exe, err := resolveExecutable()
	if err != nil {
		return Env{}, err
	}
	return Env{
		Config:     cfg,
		Work:       cfg.WorkDir,
		ID:         id,
		Executable: exe,
		Table:      parse.Default(),
		PDFRuntime: build.NewLazyPDFRuntime(ctx),
		OCRCapture: ocr.CaptureService{},
		Verify:     releaseverify.Verify,
		Fixtures:   defaultFixtures(),
	}, nil
}

func (e Env) table() parse.Table {
	if e.Table != nil {
		return e.Table
	}
	return parse.Default()
}

func (e Env) verify() build.PairVerifier {
	if e.Verify != nil {
		return e.Verify
	}
	return releaseverify.Verify
}

func (e Env) ocrCapture() build.OCRCapture {
	if e.OCRCapture != nil {
		return e.OCRCapture
	}
	return ocr.CaptureService{}
}

func (e Env) buildOptions(ctx context.Context) build.RunOptions {
	pdfRuntime := e.PDFRuntime
	if pdfRuntime == nil {
		pdfRuntime = build.NewLazyPDFRuntime(ctx)
	}
	return build.RunOptions{
		Config:      e.Config,
		ParserTable: e.table(),
		PDFRuntime:  pdfRuntime,
		OCRCapture:  e.ocrCapture(),
	}.WithPairVerifier(e.verify())
}

func (e Env) executable() (string, error) {
	if e.Executable != "" {
		return e.Executable, nil
	}
	return resolveExecutable()
}

func (e Env) dense() (json.RawMessage, error) {
	recipe := steprecipe.Dense()
	if e.denseFn != nil {
		recipe = e.denseFn()
	}
	raw, err := json.Marshal(recipe)
	if err != nil {
		return nil, fail(CodeRuntime, err)
	}
	if _, err = steprecipe.DecodeDense(raw); err != nil {
		return nil, fail(CodeRuntime, err)
	}
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil {
		return nil, fail(CodeRuntime, err)
	}
	return canonical, nil
}

func (e Env) rules() Rules {
	if e.rulesFn != nil {
		return e.rulesFn()
	}
	return PolicyRules()
}

func (e Env) fixtures() fs.FS {
	if e.Fixtures != nil {
		return e.Fixtures
	}
	return defaultFixtures()
}

func resolveExecutable() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", fail(CodeRuntime, err)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fail(CodeRuntime, err)
	}
	return resolved, nil
}

type emptyFS struct{}

func (emptyFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }

func defaultFixtures() fs.FS { return emptyFS{} }

func bindFixtures(fixtures fs.FS) (map[string]Member, error) {
	if fixtures == nil {
		return nil, fail(CodeFreeze, errors.New("embedded fixtures unavailable"))
	}
	bound := map[string]Member{}
	seen := map[string]bool{}
	err := fs.WalkDir(fixtures, ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if path == "." && errors.Is(walkErr, fs.ErrNotExist) {
				return fail(CodeFreeze, errors.New("embedded fixtures missing"))
			}
			return fail(CodeIO, walkErr)
		}
		if path == "." || entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fail(CodeUnsafePath, errors.New("non-regular embedded fixture"))
		}
		if !validKey(path) {
			return fail(CodeUnsafePath, errors.New("invalid embedded fixture key"))
		}
		folded := strings.ToLower(path)
		if seen[folded] {
			return fail(CodeUnsafePath, errors.New("aliased embedded fixture key"))
		}
		seen[folded] = true
		file, openErr := fixtures.Open(path)
		if openErr != nil {
			return fail(CodeIO, openErr)
		}
		data, readErr := io.ReadAll(io.LimitReader(file, maxFixtureBytes+1))
		_ = file.Close()
		if readErr != nil {
			return fail(CodeIO, readErr)
		}
		if int64(len(data)) > maxFixtureBytes {
			return fail(CodeFreeze, errTooLarge)
		}
		bound[path] = memberOf(data)
		return nil
	})
	if err != nil {
		return nil, err
	}
	growth, ok := bound["growth.json"]
	if !ok || growth.Size == 0 {
		return nil, fail(CodeFreeze, errors.New("embedded growth fixture missing"))
	}
	return bound, nil
}
