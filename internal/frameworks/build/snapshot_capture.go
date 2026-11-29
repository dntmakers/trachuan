package build

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

type CapturedFile struct {
	Path   string
	Size   int64
	SHA256 string
}

type OCRCapture interface {
	Capture(context.Context, []byte, string, string, func(context.Context, []byte) (int, error)) ([]CapturedFile, error)
}

type OCRCaptureFunc func(context.Context, []byte, string, string, func(context.Context, []byte) (int, error)) ([]CapturedFile, error)

func (f OCRCaptureFunc) Capture(ctx context.Context, registry []byte, work, output string, count func(context.Context, []byte) (int, error)) ([]CapturedFile, error) {
	return f(ctx, registry, work, output, count)
}

type recipePair struct{ snapshot, parse int }

func newRunRecipePair() recipePair { return recipePair{snapshot: 2, parse: 5} }

func captureSnapshot(ctx context.Context, dir, work string, data []byte, capture OCRCapture, count func(context.Context, []byte) (int, error), stage *stagedOutputs) error {
	if capture == nil {
		return fmt.Errorf("OCR capture unavailable")
	}
	files, err := capture.Capture(ctx, data, work, dir, count)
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
