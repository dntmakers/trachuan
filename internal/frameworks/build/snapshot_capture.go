package build

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

const (
	MaxOCRWaiverBytes    = 16 * 1024 * 1024
	MaxOCRApprovalBytes  = 16 * 1024 * 1024
	MaxMappingEdgesBytes = 16 * 1024 * 1024
)

type CapturedFile struct {
	Path   string
	Size   int64
	SHA256 string
}

type OCREditionKey struct {
	Code    string
	Version string
}

type OCRGateDecision struct {
	Admitted    bool
	Flagged     bool
	Corrected   bool
	Pages       []string
	PagesSHA256 string
}

type OCRCaptureRequest struct {
	Registry  []byte
	Waivers   []byte
	Approvals []byte
	Table     parse.Table
	Work      string
	Output    string
	Count     func(context.Context, []byte) (int, error)
	Selection int
}

type OCRCapture interface {
	Capture(context.Context, OCRCaptureRequest) ([]CapturedFile, error)
	Verify(string, *registry.Registry, map[string]string, int) error
	Gate(string, *registry.Registry, map[string]string, []byte, []byte, int) (map[OCREditionKey]OCRGateDecision, error)
}

type OCRCaptureFunc func(context.Context, OCRCaptureRequest) ([]CapturedFile, error)

func (f OCRCaptureFunc) Capture(ctx context.Context, request OCRCaptureRequest) ([]CapturedFile, error) {
	return f(ctx, request)
}

func (f OCRCaptureFunc) Verify(_ string, _ *registry.Registry, _ map[string]string, _ int) error {
	return fmt.Errorf("OCR verifier unavailable")
}

func (f OCRCaptureFunc) Gate(_ string, _ *registry.Registry, _ map[string]string, _, _ []byte, _ int) (map[OCREditionKey]OCRGateDecision, error) {
	return nil, fmt.Errorf("OCR gate unavailable")
}

func verifyReadSnapshot(frozen *snapshotParseInputs, capture OCRCapture) error {
	if steprecipe.OCRSelection(frozen.manifest.Recipe.Version) == 0 {
		return nil
	}
	validation := *frozen
	validation.files = map[string][]byte{}
	validation.hashes = map[string]string{}
	validation.loaded = map[string]bool{}
	inputs, err := snapshotInputsFrozen(&validation)
	if err != nil {
		return err
	}
	if err = validateFrozenSnapshot(&validation, stepRecipe("snapshot"), inputs); err != nil {
		return err
	}
	return verifySnapshotOCR(frozen, capture)
}

func verifySnapshotOCR(frozen *snapshotParseInputs, capture OCRCapture) error {
	selection := steprecipe.OCRSelection(frozen.manifest.Recipe.Version)
	if selection == 0 {
		return nil
	}
	if capture == nil {
		return fmt.Errorf("OCR verifier unavailable")
	}
	if err := capture.Verify(frozen.dir, frozen.registry, frozen.manifest.Outputs, selection); err != nil {
		return fmt.Errorf("verify OCR snapshot: %w", err)
	}
	return nil
}

type recipePair struct{ snapshot, parse int }

func newRunRecipePair() recipePair { return recipePair{snapshot: 4, parse: 7} }

func parseVersionFor(pair recipePair, snapshot int) int {
	for _, version := range []int{pair.parse, newRunRecipePair().parse} {
		if steprecipe.ValidPair(snapshot, version) {
			return version
		}
	}
	for _, c := range steprecipe.Combinations() {
		if c.Snapshot == snapshot {
			return c.Parse
		}
	}
	return 0
}

func runRecipePair(requested recipePair, step string, exists bool, frozen *snapshotParseInputs, r *recipe) (recipePair, error) {
	pair := requested
	if pair == (recipePair{}) {
		pair = newRunRecipePair()
	}
	if !steprecipe.ValidPair(pair.snapshot, pair.parse) {
		return pair, fmt.Errorf("invalid recipe pair")
	}
	if step == "snapshot" {
		if exists {
			pair.snapshot = frozen.manifest.Recipe.Version
		}
		r.Version = pair.snapshot
		if selection := steprecipe.OCRSelection(pair.snapshot); selection != 0 {
			r.Parameters["ocr_selection"] = selection
		}
	}
	return pair, nil
}

func SourceRegistry(table parse.Table) (*registry.Registry, error) {
	cfg, err := ConfigFromEnv()
	if err != nil {
		return nil, err
	}
	return SourceRegistryAt(cfg.RegistryPath, table)
}

func SourceRegistryAt(registryPath string, table parse.Table) (*registry.Registry, error) {
	if registryPath == "" {
		return nil, fmt.Errorf("registry path is required")
	}
	if !filepath.IsAbs(registryPath) {
		return nil, fmt.Errorf("registry path must be absolute")
	}
	data, err := readFile(registryPath)
	if err != nil {
		return nil, err
	}
	reg, err := registry.ParseForCapture(bytes.NewReader(data), table)
	if err != nil {
		return nil, hide("validate registry", err)
	}
	return reg, nil
}

func captureSnapshot(ctx context.Context, request OCRCaptureRequest, capture OCRCapture, stage *stagedOutputs) error {
	if capture == nil {
		return fmt.Errorf("OCR capture unavailable")
	}
	dir := request.Output
	files, err := capture.Capture(ctx, request)
	if err != nil {
		return fmt.Errorf("capture OCR: %w", err)
	}
	selection := false
	for _, file := range files {
		if file.Path == "ocr/selection.jsonl" {
			selection = true
		}
		if !filepath.IsLocal(file.Path) || !strings.HasPrefix(file.Path, "ocr/") || filepath.ToSlash(filepath.Clean(file.Path)) != file.Path {
			return unsafePathError{fmt.Errorf("invalid OCR capture path")}
		}
		hash, size, hashErr := hashStagedOutput(filepath.Join(dir, file.Path))
		if hashErr != nil {
			return hashErr
		}
		if hash != file.SHA256 || size != file.Size {
			return fmt.Errorf("OCR capture file changed")
		}
		if err = stage.recordHash(dir, file.Path, file.SHA256); err != nil {
			return err
		}
	}
	if !selection {
		return fmt.Errorf("OCR selection missing")
	}
	return nil
}
