//go:build !darwin

package ocr

import "errors"

func renameExclusive(_ int, _, _ string) error {
	return errors.New("OCR state publication requires Darwin")
}

func renameBundleExclusive(_ int, _ string, _ int, _ string) error {
	return errors.New("OCR state publication requires Darwin")
}
