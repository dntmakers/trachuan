package ocr

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/pdftext"
)

func TestCISBenchmark_BindingMatrix(t *testing.T) {
	t.Parallel()
	t.Run("rendered source mismatch", func(t *testing.T) {
		managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
		renderer := &fakePrepareRenderer{dir: t.TempDir(), info: pdftext.Version, raster: pdftext.Version, pages: prepareVisionImages(t)}
		images, err := RenderVisionPages(context.Background(), renderer, []byte("foreign synthetic PDF"), 2)
		if err != nil {
			t.Fatal(err)
		}
		defer images.Close()
		err = prepareVisionSource(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client)
		if err == nil || !strings.Contains(err.Error(), "source") || *calls != 0 {
			t.Errorf("foreign render accepted: sends=%d error=%v", *calls, err)
		}
	})
	t.Run("rendered source matches", func(t *testing.T) {
		managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
		pdf := []byte("matching synthetic PDF")
		cap.SourceSHA256 = hashLine(pdf)
		reg.Frameworks[0].Files[0].SHA256, reg.OCRCaps[0] = cap.SourceSHA256, cap
		renderer := &fakePrepareRenderer{dir: t.TempDir(), info: pdftext.Version, raster: pdftext.Version, pages: prepareVisionImages(t)}
		images, err := RenderVisionPages(context.Background(), renderer, pdf, 2)
		if err != nil {
			t.Fatal(err)
		}
		defer images.Close()
		err = prepareVisionSource(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client)
		if *calls == 0 || (err != nil && strings.Contains(err.Error(), "source identity mismatch")) {
			t.Errorf("matching render rejected: sends=%d error=%v", *calls, err)
		}
	})
	known := "a15e9005d275431449d79b34072a52c543caf42cbe1cb6aa0a12f2691a02ce2c"
	for _, tc := range []struct{ name, code, version, hash string }{
		{"known edition", "cisbenchocifoundations", "v3.1.2", strings.Repeat("a", 64)},
		{"known digest", "invented", "v1", known},
		{"uppercase", "invented", "v1", strings.ToUpper(known)},
		{"malformed", "invented", "v1", "bad"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewEstimate(tc.code, tc.version, tc.hash, 1, parse.Default()); err == nil {
				t.Error("NewEstimate accepted an invalid source identity")
			}
			estimate := Estimate{Code: tc.code, Version: tc.version, PDFSHA256: tc.hash}
			err := WriteEstimate(context.Background(), "", estimate, parse.Default())
			if err == nil || !strings.Contains(err.Error(), "benchmark parser binding") {
				t.Errorf("WriteEstimate did not reject the identity first: %v", err)
			}
		})
	}
	estimate, err := NewEstimate("invented", "v1", strings.Repeat("a", 64), 1, parse.Default())
	if err != nil || estimate.Code != "invented" || estimate.PDFSHA256 != strings.Repeat("a", 64) {
		t.Errorf("valid estimate rejected: %v", err)
	}
}

func TestEstimate_PrivateCanonicalAndNoLedger(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "work")
	if mkdirErr := os.Mkdir(work, 0700); mkdirErr != nil {
		t.Fatal(mkdirErr)
	}
	estimate := Estimate{SchemaVersion: 1, Code: "example", Version: "2025", PDFSHA256: strings.Repeat("a", 64), PageCount: 2, VisionRequests: 2, CheckerReservationMicroUSD: claudeReservation}
	if writeErr := WriteEstimate(context.Background(), work, estimate, parse.Default()); writeErr != nil {
		t.Fatal(writeErr)
	}
	entries, err := os.ReadDir(filepath.Join(work, "ocr-estimates"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries %v: %v", entries, err)
	}
	data, err := os.ReadFile(filepath.Join(work, "ocr-estimates", entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"schema_version":1,"code":"example","version":"2025","pdf_sha256":"` + strings.Repeat("a", 64) + `","page_count":2,"vision_requests":2,"checker_reservation_microusd":4640000}`
	if string(data) != want {
		t.Fatalf("estimate = %s", data)
	}
	if _, err := os.Stat(filepath.Join(work, "ocr")); !os.IsNotExist(err) {
		t.Fatalf("ocr directory exists: %v", err)
	}
	if err := initLedgerForHomeContext(context.Background(), root, work, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("initialize after estimate: %v", err)
	}
}
