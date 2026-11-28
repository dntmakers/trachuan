//go:build !darwin

package ocr

import "errors"

func renameExclusive(_ int, _, _ string) error {
	return errors.New("OCR state publication requires Darwin")
}
