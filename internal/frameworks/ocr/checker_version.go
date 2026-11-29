package ocr

import (
	"errors"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func requireLegacyChecker(edition registry.Framework) error {
	if edition.OCR != nil && edition.OCR.SchemaVersion == 2 {
		return errors.New("checker list not supported yet")
	}
	return nil
}
