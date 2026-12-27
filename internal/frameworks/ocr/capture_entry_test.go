package ocr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/testwait"

	"golang.org/x/sys/unix"
	"gopkg.in/yaml.v3"
)

func captureRegistry() string {
	return fmt.Sprintf(`frameworks:
  - code: alpha
    version: "1.0"
    name: Alpha
    publisher: Example
    language: en
    access: free
    %s_kind: CC BY
    %s_url: https://example.test/license
    released: 2020-01-01
    ordinal: 1
    citation_scheme: shared
    aliases: ["Alpha Standard"]
    files:
      - path: alpha.txt
        sha256: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
        size: 1
        role: text
        format: txt
    parser: ""
    expected_controls: 2
`, "lic"+"ence", "lic"+"ence")
}

func captureForManaged(ctx context.Context, raw []byte, managed, workRoot, outDir string, pageCounter func(context.Context, []byte) (int, error)) ([]CapturedFile, error) {
	reg, err := registry.ParseWithTable(bytes.NewReader(raw), parse.Default())
	if err != nil {
		return nil, err
	}
	return captureParsed(ctx, reg, managed, workRoot, outDir, pageCounter, nil)
}

func TestCapture_RejectsInvalidRegistryBytes(t *testing.T) {
	_, err := Capture(context.Background(), []byte("not a registry"), parse.Default(), t.TempDir(), t.TempDir(), nil, nil)
	if err == nil {
		t.Fatal("accepted invalid registry bytes")
	}
}

func TestCapture_CustomCISBinding(t *testing.T) {
	store, work, _, _ := testBundleStore(t)
	managed := store.ledger.lock.path
	if err := store.ledger.Close(); err != nil {
		t.Fatal(err)
	}
	out := privateOutput(t)
	if mkdirErr := os.Mkdir(filepath.Join(out, "files"), 0700); mkdirErr != nil {
		t.Fatal(mkdirErr)
	}
	data := []byte("invented")
	if writeErr := os.WriteFile(filepath.Join(out, "files", "source.pdf"), data, 0600); writeErr != nil {
		t.Fatal(writeErr)
	}
	sha := hashLine(data)
	table := parse.Table{"invented-ocr": {CitationScheme: "cis-benchmark", FirstEdition: true, EditionCode: "invented", EditionVersion: "v1", Revision: "1", SourceSHA: sha, Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return nil, nil }}}
	f := registry.Framework{
		Code: "invented", Version: "v1", Name: "Invented", Publisher: "Example", Language: "en",
		Parser: "invented-ocr", ParseSource: "source.pdf", Access: "licensed", Ordinal: 1, CitationScheme: "cis-benchmark",
		OCR:   &registry.OCR{SchemaVersion: 1, Source: "source.pdf", VisionRecipe: registry.VisionRecipeV1, VisionTerms: "vision", CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: "checker"},
		Files: []registry.File{{Path: "source.pdf", SHA256: sha, Size: int64(len(data)), Role: "text", Format: "pdf"}},
	}
	raw, err := yaml.Marshal(registry.Registry{
		Frameworks: []registry.Framework{f},
		OCRCaps:    []registry.OCRCap{{Code: f.Code, Version: f.Version, SourceSHA256: sha, ApprovedOn: "2026-01-01", VisionRequests: 1, CheckerUSD: "1.00"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseForCapture(bytes.NewReader(raw), table)
	if err != nil {
		t.Fatal(err)
	}
	if _, capErr := reg.OCRCapFor(f.Code, f.Version, sha, reg.ParserTable); capErr != nil {
		t.Errorf("custom-table cap failed: %v", capErr)
	}
	_, err = captureParsedWith(t.Context(), reg, managed, work, out, nil, nil, nil, 1)
	if err != nil {
		t.Fatalf("custom-table capture failed: %v", err)
	}
}

func TestCapture_UsesInjectedOCRParser(t *testing.T) {
	entry := parse.PDFParser{Revision: "1", SourceSHA: strings.Repeat("a", 64), Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return nil, nil }}
	table := parse.Table{"invented": entry}
	raw := strings.NewReplacer("alpha.txt", "alpha.pdf", "format: txt", "format: pdf", "parser: \"\"", "parser: invented\n    parse_source: alpha.pdf").Replace(captureRegistry())
	raw += "    ocr:\n      schema_version: 1\n      source: alpha.pdf\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n"
	if _, err := registry.ParseWithTable(strings.NewReader(raw), table); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	_, err := Capture(context.Background(), []byte(raw), table, t.TempDir(), t.TempDir(), nil, nil)
	if err == nil || !strings.Contains(err.Error(), "account home override refused") {
		t.Fatalf("capture did not reach selection setup: %v", err)
	}
}

func TestCapture_MissingPointerAfterUseFails(t *testing.T) {
	store, work, _, _ := testBundleStore(t)
	managed := store.ledger.lock.path
	if err := store.ledger.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(managed, "work-root.json")); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(filepath.Dir(work), "out")
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := captureForManaged(context.Background(), []byte(captureRegistry()), managed, work, output, nil); err == nil {
		t.Fatal("capture accepted a used ledger without its pointer")
	}
}

func TestCapture_RejectsEachInitializationTrace(t *testing.T) {
	requireOCRFS(t)
	for _, tc := range []struct{ trace, data string }{{"ocr", ""}, {"work-root.json", "trace"}, {"ledger-checkpoint.json", "trace"}, {"lock", "trace"}, {"lock", ""}} {
		trace := tc.trace
		t.Run(trace+fmt.Sprint(len(tc.data)), func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			work, managed := filepath.Join(root, "work"), filepath.Join(root, "managed")
			if err = os.Mkdir(work, 0700); err != nil {
				t.Fatal(err)
			}
			if trace == "ocr" {
				err = os.Mkdir(filepath.Join(work, trace), 0700)
			} else {
				if err = os.Mkdir(managed, 0700); err == nil {
					err = os.WriteFile(filepath.Join(managed, trace), []byte(tc.data), 0600)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			_, err = openLedgerState(context.Background(), managed, work, time.Now, true)
			if err == nil || errors.Is(err, errOCRNotInitialized) {
				t.Fatalf("accepted initialization trace: %v", err)
			}
		})
	}
}

func TestCapture_NoRootWritesEmptySelection(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work, output := filepath.Join(root, "work"), filepath.Join(root, "out")
	for _, dir := range []string{work, output} {
		if err = os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	files, err := captureForManaged(context.Background(), []byte(captureRegistry()), filepath.Join(root, "managed"), work, output, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != "ocr/selection.jsonl" || files[0].Size != 0 || files[0].SHA256 != hashLine(nil) {
		t.Fatalf("files: %+v", files)
	}
	data, err := os.ReadFile(filepath.Join(output, "ocr", "selection.jsonl"))
	if err != nil || len(data) != 0 {
		t.Fatalf("selection: %q %v", data, err)
	}
	reg, err := registry.ParseWithTable(bytes.NewReader([]byte(captureRegistry())), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyReplay(output, reg, testSealedBindings(t, output)); err != nil {
		t.Fatal(err)
	}
}

func TestSealCapture_SelectionSizeBoundary(t *testing.T) {
	t.Parallel()
	requireOCRFS(t)
	base := bundleSelection{SchemaVersion: 1, Code: "a", Version: "1", PDFSHA256: strings.Repeat("a", 64), Vision: bundleStatus{Status: "missing"}, Checker: bundleStatus{Status: "missing"}}
	encoded, _, err := encodeBundleSelection([]bundleSelection{base})
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range []int{0, 1} {
		t.Run(fmt.Sprint(extra), func(t *testing.T) {
			root, e := filepath.EvalSymlinks(t.TempDir())
			if e != nil {
				t.Fatal(e)
			}
			out, e := os.Open(root)
			if e != nil {
				t.Fatal(e)
			}
			defer func() { _ = out.Close() }()
			code := strings.Repeat("a", 1+16*1024*1024-len(encoded)+extra)
			row := captureRow{SchemaVersion: 1, Code: code, Version: "1", PDFSHA256: base.PDFSHA256, Vision: captureStatus{Status: "missing"}, Checker: captureStatus{Status: "missing"}}
			_, e = sealCapture([]captureRow{row}, nil, nil, nil, out)
			if extra == 1 {
				if e == nil {
					t.Fatal("oversized selection published")
				}
				if _, statErr := os.Stat(filepath.Join(root, "ocr")); !os.IsNotExist(statErr) {
					t.Fatalf("output published: %v", statErr)
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			data, e := os.ReadFile(filepath.Join(root, "ocr", "selection.jsonl"))
			if e != nil || len(data) != 16*1024*1024 {
				t.Fatalf("selection size %d: %v", len(data), e)
			}
			reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: code, Version: "1", Parser: "synthetic", OCR: &registry.OCR{SchemaVersion: 1, Source: "file.pdf", VisionRecipe: registry.VisionRecipeV1}, Files: []registry.File{{Path: "file.pdf", Role: "text", Format: "pdf", SHA256: base.PDFSHA256}}}}}
			if _, e = VerifyReplay(root, reg, testSealedBindings(t, root)); e != nil {
				t.Fatal(e)
			}
			reg.Frameworks[0].OCR.VisionRecipe = "unknown"
			if _, e = VerifyReplay(root, reg, testSealedBindings(t, root)); e == nil {
				t.Fatal("accepted unknown Vision recipe without a verified bundle")
			}
		})
	}
}

func TestReplay_RejectsUnknownOCRVersionWithoutVerifiedBundle(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	row := captureRow{SchemaVersion: 1, Code: "a", Version: "1", PDFSHA256: strings.Repeat("a", 64), Vision: captureStatus{Status: "missing"}, Checker: captureStatus{Status: "missing"}}
	if _, err = sealCapture([]captureRow{row}, nil, nil, nil, out); err != nil {
		t.Fatal(err)
	}
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "a", Version: "1", Parser: "parser", OCR: &registry.OCR{SchemaVersion: 4, Source: "file.pdf"}, Files: []registry.File{{Path: "file.pdf", Role: "text", Format: "pdf", SHA256: row.PDFSHA256}}}}}
	if _, err = VerifyReplay(root, reg, testSealedBindings(t, root)); err == nil {
		t.Fatal("accepted unknown OCR version")
	}
}

func TestReplay_RejectsOversizedSelection(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "ocr")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "selection.jsonl"), []byte(strings.Repeat("x", 16*1024*1024+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyReplay(root, &registry.Registry{}, testSealedBindings(t, root)); err == nil || !strings.Contains(err.Error(), "size or digest mismatch") {
		t.Fatalf("oversized selection: %v", err)
	}
}

func TestCapture_LockHeldDuringSeal(t *testing.T) {
	requireOCRFS(t)
	store, work, _, _ := testBundleStore(t)
	managed := store.ledger.lock.path
	if err := store.ledger.Close(); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(filepath.Dir(work), "out")
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal(err)
	}
	originalSync, originalFlock := syncFile, flockLedger
	attempted := make(chan struct{}, 1)
	writerDone := make(chan error, 1)
	flockLedger = func(fd, flags int) error {
		err := originalFlock(fd, flags)
		if errors.Is(err, unix.EWOULDBLOCK) {
			select {
			case attempted <- struct{}{}:
			default:
			}
		}
		return err
	}
	started := false
	syncFile = func(f *os.File) error {
		if f.Name() == "selection.jsonl" {
			started = true
			go func() {
				writer, err := openLedger(managed, work)
				if err == nil {
					err = writer.Close()
				}
				writerDone <- err
			}()
			select {
			case <-attempted:
			case <-testwait.Context(t, context.Background()).Done():
				return errors.New("writer did not attempt lock")
			}
			select {
			case err := <-writerDone:
				return fmt.Errorf("writer finished during sealing: %v", err)
			default:
			}
		}
		return originalSync(f)
	}
	defer func() { syncFile, flockLedger = originalSync, originalFlock }()
	_, err := captureForManaged(context.Background(), []byte(captureRegistry()), managed, work, output, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !started {
		t.Fatal("selection was not sealed")
	}
	select {
	case err = <-writerDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("writer did not acquire lock after capture")
	}
}

func TestCapture_NoRootMarksOCREditionsMissing(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work, output := filepath.Join(root, "work"), filepath.Join(root, "out")
	for _, dir := range []string{work, output, filepath.Join(output, "files")} {
		if err = os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	pdf := []byte("synthetic PDF")
	if err = os.WriteFile(filepath.Join(output, "files", "alpha.pdf"), pdf, 0600); err != nil {
		t.Fatal(err)
	}
	vision := registry.OCRTerms{Provider: "google-vision", AccountProfile: "google-vision-trachuan", Operations: []registry.OCROperation{{Origin: "https://vision.googleapis.com", Method: "POST", Path: "/v1/images:annotate"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://cloud.google.com/vision"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	checker := registry.OCRTerms{Provider: "claude", AccountProfile: "claude-commercial-standard", Operations: []registry.OCROperation{{Origin: "https://api.anthropic.com", Method: "POST", Path: "/v1/messages"}, {Origin: "https://api.anthropic.com", Method: "POST", Path: "/v1/messages/count_tokens"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://www.anthropic.com"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "alpha", Version: "1", Parser: "invented", OCR: &registry.OCR{SchemaVersion: 1, Source: "alpha.pdf", VisionRecipe: registry.VisionRecipeV1, VisionTerms: "vision", CheckerTerms: "checker"}, Files: []registry.File{{Path: "alpha.pdf", Role: "text", Format: "pdf", Size: int64(len(pdf)), SHA256: hashLine(pdf)}}}}, OCRProviderTerms: map[string]registry.OCRTerms{"vision": vision, "checker": checker}}
	_, err = captureParsed(context.Background(), reg, filepath.Join(root, "managed"), work, output, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(output, "ocr", "selection.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"schema_version":1,"code":"alpha","version":"1","pdf_sha256":"3360511a4e8579dd6fa69558abd4de2c07ae4366d36cd001ddfa4b71ee37aeee","vision":{"status":"missing","manifest_sha256":null},"checker":{"status":"missing","manifest_sha256":null}}` + "\n"
	if string(data) != want {
		t.Fatalf("v1 selection changed: %s", data)
	}
	rows, err := decodeBundleSelection(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Vision.Status != "missing" || rows[0].Checker.Status != "missing" {
		t.Fatalf("rows: %+v", rows)
	}
	decisions, err := OCRGate(output, reg, testSealedBindings(t, output), nil)
	if err != nil || len(decisions) != 1 || decisions[EditionKey{Code: "alpha", Version: "1"}].Admitted {
		t.Fatalf("missing bundles: %+v, %v", decisions, err)
	}
}

func TestCapture_EmptySelectionDoesNotAccessHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	out, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(out, 0700); err != nil {
		t.Fatal(err)
	}
	files, err := Capture(context.Background(), []byte(captureRegistry()), parse.Default(), t.TempDir(), out, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != "ocr/selection.jsonl" || files[0].Size != 0 {
		t.Fatalf("unexpected capture: %+v", files)
	}
	data, err := os.ReadFile(filepath.Join(out, "ocr", "selection.jsonl"))
	if err != nil || len(data) != 0 {
		t.Fatalf("invalid empty selection: %v", err)
	}
	if _, err = os.Stat(filepath.Join(home, "Library")); !os.IsNotExist(err) {
		t.Fatalf("managed path accessed: %v", err)
	}
	reg, err := registry.ParseWithTable(bytes.NewReader([]byte(captureRegistry())), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	bound := map[string]string{"ocr/selection.jsonl": files[0].SHA256}
	if _, err = VerifyReplay(out, reg, bound); err != nil {
		t.Fatal(err)
	}
	if _, err = OCRGate(out, reg, bound, nil); err != nil {
		t.Fatal(err)
	}
}
