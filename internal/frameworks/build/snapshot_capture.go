package build

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
)

const MaxOCRWaiverBytes = 16 * 1024 * 1024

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
	Admitted bool
	Flagged  bool
	Pages    []string
}

type OCRCapture interface {
	Capture(context.Context, []byte, parse.Table, string, string, func(context.Context, []byte) (int, error)) ([]CapturedFile, error)
	Verify(string, *registry.Registry, map[string]string) error
	Gate(string, *registry.Registry, map[string]string, []byte) (map[OCREditionKey]OCRGateDecision, error)
}

type OCRCaptureFunc func(context.Context, []byte, parse.Table, string, string, func(context.Context, []byte) (int, error)) ([]CapturedFile, error)

func (f OCRCaptureFunc) Capture(ctx context.Context, registry []byte, table parse.Table, work, output string, count func(context.Context, []byte) (int, error)) ([]CapturedFile, error) {
	return f(ctx, registry, table, work, output, count)
}

func (f OCRCaptureFunc) Verify(_ string, _ *registry.Registry, _ map[string]string) error {
	return fmt.Errorf("OCR verifier unavailable")
}

func (f OCRCaptureFunc) Gate(_ string, _ *registry.Registry, _ map[string]string, _ []byte) (map[OCREditionKey]OCRGateDecision, error) {
	return nil, fmt.Errorf("OCR gate unavailable")
}

func verifyReadSnapshot(frozen *snapshotParseInputs, capture OCRCapture) error {
	if frozen.manifest.Recipe.Version != 3 {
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
	if frozen.manifest.Recipe.Version != 3 {
		return nil
	}
	if capture == nil {
		return fmt.Errorf("OCR verifier unavailable")
	}
	if err := capture.Verify(frozen.dir, frozen.registry, frozen.manifest.Outputs); err != nil {
		return fmt.Errorf("verify OCR snapshot: %w", err)
	}
	return nil
}

type recipePair struct{ snapshot, parse int }

func newRunRecipePair() recipePair { return recipePair{snapshot: 3, parse: 6} }

func captureSnapshot(ctx context.Context, dir, work string, data []byte, table parse.Table, capture OCRCapture, count func(context.Context, []byte) (int, error), stage *stagedOutputs) error {
	if capture == nil {
		return fmt.Errorf("OCR capture unavailable")
	}
	files, err := capture.Capture(ctx, data, table, work, dir, count)
	if err != nil {
		return fmt.Errorf("capture OCR: %w", err)
	}
	selection := false
	for _, file := range files {
		if file.Path == "ocr/selection.jsonl" {
			selection = true
		}
		if !filepath.IsLocal(file.Path) || !strings.HasPrefix(file.Path, "ocr/") || filepath.ToSlash(filepath.Clean(file.Path)) != file.Path {
			return fmt.Errorf("invalid OCR capture path")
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
