package ocr

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestCheckerList_ReplayUnsupported(t *testing.T) {
	edition := registry.Framework{Code: "example", Version: "2025", Parser: "parser", OCR: &registry.OCR{SchemaVersion: 2}}
	reg := &registry.Registry{Frameworks: []registry.Framework{edition}}
	if _, err := VerifyReplay("", reg, nil); err == nil || !strings.Contains(err.Error(), "checker list not supported yet") {
		t.Fatalf("error=%v", err)
	}
}
