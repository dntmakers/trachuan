package ocr

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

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
	estimate := Estimate{SchemaVersion: 1, Code: "example", Version: "2025", PDFSHA256: "abcd", PageCount: 2, VisionRequests: 2, CheckerReservationMicroUSD: claudeReservation}
	if writeErr := WriteEstimate(context.Background(), work, estimate); writeErr != nil {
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
	want := `{"schema_version":1,"code":"example","version":"2025","pdf_sha256":"abcd","page_count":2,"vision_requests":2,"checker_reservation_microusd":4640000}`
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
