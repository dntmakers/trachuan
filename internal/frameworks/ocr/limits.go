package ocr

import "errors"

const maxPageBytes = 7_000_000
const maxPageTextBytes = 1_000_000
const maxPages = 500
const maxVisionWireBytes = 10_000_000
const maxCheckerWireBytes = 100_000_000

func checkWireSize(provider string, size int) error {
	limit := 0
	switch provider {
	case "vision":
		limit = maxVisionWireBytes
	case "claude":
		limit = maxCheckerWireBytes
	default:
		return errors.New("unknown OCR provider")
	}
	if size <= 0 || size > limit {
		return errors.New("OCR request size exceeds limit")
	}
	return nil
}
