package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func TestCaptureSelection_NoOCREditions(t *testing.T) {
	rows, err := captureSelection(context.Background(), nil, &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "example", Version: "1", Parser: "parser"}}}, nil, nil, nil)
	if err != nil || len(rows) != 0 {
		t.Fatalf("selection: %v %v", rows, err)
	}
}

func TestCaptureSelection_PDFReadError(t *testing.T) {
	failure := errors.New("read failed")
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "example", Version: "1", Parser: "parser", OCR: &registry.OCR{Source: "example.pdf"}, Files: []registry.File{{Path: "example.pdf", SHA256: hashLine([]byte("invented")), Role: "text", Format: "pdf"}}}}}
	_, err := captureSelection(context.Background(), nil, reg, func(registry.File) ([]byte, error) { return nil, failure }, nil, nil)
	if !errors.Is(err, failure) {
		t.Fatalf("source failure: %v", err)
	}
}

func TestCaptureSelection_NoRootAndOrder(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(root, "work"), 0700); err != nil {
		t.Fatal(err)
	}
	pdf := []byte("synthetic")
	terms := registry.OCRTerms{Provider: "google-vision", AccountProfile: "google-vision-trachuan", Operations: []registry.OCROperation{{Origin: "https://vision.googleapis.com", Method: "POST", Path: "/v1/images:annotate"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://cloud.google.com/vision"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	checker := registry.OCRTerms{Provider: "claude", AccountProfile: "claude-commercial-standard", Operations: []registry.OCROperation{{Origin: "https://api.anthropic.com", Method: "POST", Path: "/v1/messages"}, {Origin: "https://api.anthropic.com", Method: "POST", Path: "/v1/messages/count_tokens"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://www.anthropic.com"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	f := registry.Framework{Code: "z", Version: "1", Parser: "parser", OCR: &registry.OCR{SchemaVersion: 1, Source: "file.pdf", VisionRecipe: registry.VisionRecipeV1, VisionTerms: "vision", CheckerTerms: "checker"}, Files: []registry.File{{Path: "file.pdf", Role: "text", Format: "pdf", SHA256: hashLine(pdf), Size: int64(len(pdf))}}}
	g := f
	g.Code = "a"
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{f, g}, OCRProviderTerms: map[string]registry.OCRTerms{"vision": terms, "checker": checker}}
	rows, err := captureSelection(context.Background(), &captureOptions{Managed: filepath.Join(root, "managed"), Work: filepath.Join(root, "work")}, reg, func(registry.File) ([]byte, error) { return pdf, nil }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Code != "a" || rows[1].Code != "z" || rows[0].Vision.Status != "missing" || rows[0].Checker.Status != "missing" {
		t.Fatalf("rows: %+v", rows)
	}
	reg.Frameworks[0].OCR.VisionRecipe = "unknown"
	if _, err = captureSelection(context.Background(), &captureOptions{Managed: filepath.Join(root, "managed"), Work: filepath.Join(root, "work")}, reg, func(registry.File) ([]byte, error) { return pdf, nil }, nil, nil); err == nil {
		t.Fatal("accepted unknown Vision recipe without a ledger")
	}
	reg.Frameworks[0].OCR.VisionRecipe = registry.VisionRecipeV1
	delete(reg.OCRProviderTerms, "vision")
	rows, err = captureSelection(context.Background(), &captureOptions{Managed: filepath.Join(root, "managed"), Work: filepath.Join(root, "work")}, reg, func(registry.File) ([]byte, error) { return pdf, nil }, nil, nil)
	if err != nil || rows[0].Vision.Status != "invalid" || rows[0].Checker.Status != "missing" {
		t.Fatalf("unapproved: %+v %v", rows, err)
	}
}

func TestCaptureTerm_UnapprovedRecordKeepsIdentity(t *testing.T) {
	term := registry.OCRTerms{Provider: "google-vision"}
	data, err := json.Marshal(term)
	if err != nil {
		t.Fatal(err)
	}
	digest, approved := captureTerm(map[string]registry.OCRTerms{"vision": term}, "vision", "google-vision")
	if approved || digest != hashLine(data) {
		t.Fatalf("term: %q %t", digest, approved)
	}
}

func TestCaptureFailure_Classification(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		directory bool
		status    string
		failed    bool
	}{
		{"absent bundle", fs.ErrNotExist, true, "missing", false},
		{"absent member", fs.ErrNotExist, false, "invalid", false},
		{"bad bytes", errors.New("invalid"), false, "invalid", false},
		{"unsafe", releaseverify.ErrUnsafePath, false, "", true},
		{"IO", releaseverify.ErrPrivateIO, false, "", true},
		{"missing ancestor", errors.Join(releaseverify.ErrPrivateIO, releaseverify.ErrPrivateAncestorMissing), true, "", true},
		{"cancelled", context.Canceled, false, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, err := captureFailure(tc.err, tc.directory)
			if status != tc.status || (err != nil) != tc.failed || (tc.failed && !errors.Is(err, tc.err)) {
				t.Fatalf("status %q error %v", status, err)
			}
		})
	}
}
