package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFrameworkOCR_DryRunValidatesRoots(t *testing.T) {
	t.Setenv("FRAMEWORKS_WORK_DIR", "")
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	var out bytes.Buffer
	got := runFrameworksOCR(context.Background(), []string{"example", "2025", "--max-pages", "1", "--max-usd", "1.00", "--dry-run"}, &out)
	if got != 1 {
		t.Fatalf("got exit %d, want root validation failure", got)
	}
}

func TestFrameworkOCR_PrepareValidatesRootsBeforeOpeningPDF(t *testing.T) {
	t.Setenv("FRAMEWORKS_WORK_DIR", "")
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	for _, extra := range [][]string{nil, {"--retry-failed"}} {
		args := append([]string{"example", "2025", "--max-pages", "1", "--max-usd", "1"}, extra...)
		var diagnostics bytes.Buffer
		status := runFrameworksOCR(context.Background(), args, &diagnostics)
		if status != 1 || !strings.Contains(diagnostics.String(), "FRAMEWORKS_SOURCE_DIR is required") {
			t.Fatalf("status %d diagnostics %q", status, diagnostics.String())
		}
	}
}

func TestFrameworkOCR_DryRunPrivateOutput(t *testing.T) {
	t.Setenv("FRAMEWORKS_WORK_DIR", "")
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	var out, errout bytes.Buffer
	got := Run(context.Background(), []string{"frameworks", "ocr", "example", "2025", "--max-pages", "1", "--max-usd", "1", "--dry-run"}, &out, &errout)
	var initOut, initErr bytes.Buffer
	initCode := Run(context.Background(), []string{"frameworks", "ocr", "init", "--work-root", "relative"}, &initOut, &initErr)
	if got != 1 || initCode != 1 || out.String() != initOut.String() || errout.String() != initErr.String() {
		t.Fatalf("status %d stdout %q stderr %q; init status %d stdout %q stderr %q", got, out.String(), errout.String(), initCode, initOut.String(), initErr.String())
	}
}

func TestFrameworkOCR_DryRunEstimateAndIneligible(t *testing.T) {
	raw, err := os.ReadFile("../../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	terms := strings.SplitN(string(raw), "ocr_caps:", 2)[0]
	for _, tc := range []struct {
		name, text string
		eligible   bool
	}{{"blank", "  ", true}, {"text", "hello", false}} {
		t.Run(tc.name, func(t *testing.T) {
			root, rootErr := filepath.EvalSymlinks(t.TempDir())
			if rootErr != nil {
				t.Fatal(rootErr)
			}
			source, work := filepath.Join(root, "source"), filepath.Join(root, "work")
			if e := os.Mkdir(source, 0700); e != nil {
				t.Fatal(e)
			}
			if e := os.Mkdir(work, 0700); e != nil {
				t.Fatal(e)
			}
			pdf := syntheticFrameworkPDF()
			hash := fmt.Sprintf("%x", sha256.Sum256(pdf))
			if e := os.WriteFile(filepath.Join(source, "input.pdf"), pdf, 0600); e != nil {
				t.Fatal(e)
			}
			reg := terms + fmt.Sprintf(`frameworks:
- code: example
  version: '2025'
  name: Example
  publisher: Example
  language: en
  access: licensed
  released: null
  ordinal: 1
  citation_scheme: example
  aliases: []
  parser: ''
  files:
  - path: input.pdf
    sha256: %s
    size: %d
    role: guide
    format: pdf
  ocr:
    schema_version: 1
    source: input.pdf
    vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1
    checker_recipe: claude-opus-5-5/high/framework-ocr-check-1
    vision_terms: google-vision-2026-11-28
    checker_terms: claude-commercial-2026-11-28
`, hash, len(pdf))
			count := func(context.Context, []byte) (int, error) { return 1, nil }
			layout := func(context.Context, []byte) ([]string, error) { return []string{tc.text}, nil }
			runErr := executeFrameworkOCRDry(context.Background(), source, work, "example", "2025", []byte(reg), count, layout)
			v2 := strings.Replace(reg, "    schema_version: 1", "    schema_version: 2", 1)
			v2 = strings.Replace(v2, "    checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n", "", 1)
			v2 = strings.Replace(v2, "    checker_terms: claude-commercial-2026-11-28", "    checkers:\n      - checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n        checker_terms: claude-commercial-2026-11-28", 1)
			v2Err := executeFrameworkOCRDry(context.Background(), source, work, "example", "2025", []byte(v2), count, layout)
			if (v2Err == nil) != (runErr == nil) || (v2Err != nil && v2Err.Error() != runErr.Error()) {
				t.Fatalf("version 2 dry run: %v, version 1: %v", v2Err, runErr)
			}
			prepareV2Err := executeFrameworkOCR(context.Background(), source, work, "example", "2025", []byte(v2), count, layout, false, &ineligibleRenderer{})
			wantV2 := "ineligible PDF"
			if tc.eligible {
				wantV2 = "select OCR cap"
			}
			if prepareV2Err == nil || !strings.Contains(prepareV2Err.Error(), wantV2) {
				t.Fatalf("version 2 prepare: %v", prepareV2Err)
			}
			if !tc.eligible {
				renderer := &ineligibleRenderer{}
				prepareErr := executeFrameworkOCR(context.Background(), source, work, "example", "2025", []byte(reg), count, layout, false, renderer)
				if prepareErr == nil || !strings.Contains(prepareErr.Error(), "ineligible PDF") || renderer.called {
					t.Fatalf("ineligible prepare: %v, renderer called: %v", prepareErr, renderer.called)
				}
			}
			if runtime.GOOS != "darwin" {
				want := "ineligible PDF: PDF has a text layer"
				if tc.eligible {
					want = "unsafe OCR work root"
				}
				if runErr == nil || !strings.Contains(runErr.Error(), want) {
					t.Fatalf("dry run error %v, want %q", runErr, want)
				}
				for _, name := range []string{"ocr", "ocr-estimates"} {
					if _, statErr := os.Stat(filepath.Join(work, name)); !os.IsNotExist(statErr) {
						t.Fatalf("%s directory exists: %v", name, statErr)
					}
				}
				return
			}
			if (runErr == nil) != tc.eligible {
				t.Fatalf("dry run: %v", runErr)
			}
			files, globErr := filepath.Glob(filepath.Join(work, "ocr-estimates", "*.json"))
			if globErr != nil {
				t.Fatal(globErr)
			}
			if !tc.eligible {
				if len(files) != 0 {
					t.Fatal("ineligible PDF wrote estimate")
				}
				return
			}
			if len(files) != 2 {
				t.Fatalf("estimates: %v", files)
			}
			got, readErr := os.ReadFile(files[0])
			if readErr != nil {
				t.Fatal(readErr)
			}
			want := fmt.Sprintf(`{"schema_version":1,"code":"example","version":"2025","pdf_sha256":"%s","page_count":1,"vision_requests":1,"checker_reservation_microusd":4640000}`, hash)
			if string(got) != want {
				t.Fatalf("estimate %s", got)
			}
			if _, statErr := os.Stat(filepath.Join(work, "ocr")); !os.IsNotExist(statErr) {
				t.Fatalf("ocr directory exists: %v", statErr)
			}
		})
	}
}

type ineligibleRenderer struct{ called bool }

func (r *ineligibleRenderer) Preflight(context.Context) error {
	r.called = true
	return nil
}
func (r *ineligibleRenderer) Versions(context.Context) (string, string, error) {
	r.called = true
	return "", "", nil
}
func (r *ineligibleRenderer) RenderJPEG(context.Context, []byte, int) ([]string, func(), error) {
	r.called = true
	return nil, nil, nil
}

func syntheticFrameworkPDF() []byte {
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.7\n")
	offsets := []int{0}
	for i, obj := range []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 72 72] /Resources << >> >>"} {
		offsets = append(offsets, pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := pdf.Len()
	pdf.WriteString("xref\n0 4\n0000000000 65535 f \n")
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	return pdf.Bytes()
}

func TestFrameworkOCR_InitAsEdition(t *testing.T) {
	t.Setenv("FRAMEWORKS_WORK_DIR", "")
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	var diagnostics bytes.Buffer
	status := runFrameworksOCR(context.Background(), []string{"init", "2025", "--max-pages", "1", "--max-usd", "1", "--dry-run"}, &diagnostics)
	if status != 1 || !strings.Contains(diagnostics.String(), "FRAMEWORKS_SOURCE_DIR is required") {
		t.Fatalf("status %d diagnostics %q", status, diagnostics.String())
	}
}

func TestFrameworkOCR_CheckerListReachesSourceValidation(t *testing.T) {
	data, err := os.ReadFile("../../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	v1 := "    schema_version: 1\n    source: tcvn/tcvn-14423-2025.pdf\n    vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n    checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n    vision_terms: google-vision-2026-11-28\n    checker_terms: claude-commercial-2026-11-28"
	v2 := "    schema_version: 2\n    source: tcvn/tcvn-14423-2025.pdf\n    vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n    vision_terms: google-vision-2026-11-28\n    checkers:\n      - checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n        checker_terms: claude-commercial-2026-11-28"
	if !strings.Contains(string(data), v1) {
		t.Fatal("missing OCR fixture")
	}
	raw := []byte(strings.Replace(string(data), v1, v2, 1))
	for _, dry := range []bool{true, false} {
		err := executeFrameworkOCR(context.Background(), "", "", "tcvn14423", "2025", raw, nil, nil, dry, nil)
		if err == nil || !strings.Contains(err.Error(), "check source") {
			t.Fatalf("dry=%v error=%v", dry, err)
		}
	}
}
