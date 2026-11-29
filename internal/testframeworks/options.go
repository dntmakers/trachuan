//go:build integration

package testframeworks

import (
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/ocr"
)

func RunOptions() build.RunOptions {
	return build.RunOptions{OCRCapture: ocr.CaptureService{}}
}
