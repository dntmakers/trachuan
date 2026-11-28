package build

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestReleaseVersions_OCRWithoutParserExcluded(t *testing.T) {
	reg := &registry.Registry{Frameworks: []registry.Framework{
		{Code: "alpha", Version: "1", OCR: &registry.OCR{}},
		{Code: "beta", Version: "1", Parser: "invented"},
	}}
	got := releaseVersions(reg)
	if len(got) != 1 || got[0].Code != "beta" {
		t.Fatalf("release versions = %#v", got)
	}
}

func TestParseSource_OCRFailsClosed(t *testing.T) {
	data := []byte("invented input")
	sum := sha256.Sum256(data)
	sha := fmt.Sprintf("%x", sum)
	called := false
	table := parse.Table{"invented": {Revision: "1", SourceSHA: sha, Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { called = true; return nil, nil }}}
	count := 1
	f := registry.Framework{Code: "alpha", Version: "1", Parser: "invented", ParseSource: "alpha.pdf", ExpectedControls: &count, Files: []registry.File{{Path: "alpha.pdf", Role: "text", Format: "pdf", SHA256: sha, Size: int64(len(data))}}}
	_, err := ParseSourceWithTable(context.Background(), f, data, nil, table)
	if err == nil || !strings.Contains(err.Error(), "OCR parser unavailable") {
		t.Fatalf("ParseSource error = %v", err)
	}
	if called {
		t.Fatal("OCR parser called before gate is implemented")
	}
}
