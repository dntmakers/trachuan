package ocrcheck

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/store"
)

func captureRecords(t *testing.T, root string) []batchCaptureRecord {
	t.Helper()
	dir := filepath.Join(root, "ocr-check-batch-responses")
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("capture directory mode: %v %v", info, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var records []batchCaptureRecord
	for _, entry := range entries {
		info, err = entry.Info()
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("capture file mode: %v %v", info, err)
		}
		data, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
		if readErr != nil {
			t.Fatal(readErr)
		}
		var record batchCaptureRecord
		if err = json.Unmarshal(data, &record); err != nil {
			t.Fatal(err)
		}
		records = append(records, record)
	}
	return records
}

func TestBatchCapture_MalformedResponseIsRetained(t *testing.T) {
	root := t.TempDir()
	body := `{"id":`
	client := sdkForTest(func(*http.Request) (*http.Response, error) { return sdkResponse(200, "application/json", body), nil })
	ctx := withBatchCapture(context.Background(), root, "synthetic", "")
	_, err := client.CreateBatch(ctx, []Request{{Model: "claude-sonnet-5-5", Effort: "medium", CustomID: "synthetic-1"}})
	if err == nil {
		t.Fatal("expected malformed response to fail")
	}
	records := captureRecords(t, root)
	if len(records) != 1 || string(records[0].Body) != body || records[0].Status != 200 || records[0].SubmissionID != "synthetic" || len(records[0].CustomIDs) != 1 || records[0].CustomIDs[0] != "synthetic-1" {
		t.Fatalf("unexpected captures: %+v", records)
	}
}

type partialBody struct{ sent bool }

func (b *partialBody) Read(p []byte) (int, error) {
	if b.sent {
		return 0, io.ErrUnexpectedEOF
	}
	b.sent = true
	return copy(p, `{"id":"partial`), io.ErrUnexpectedEOF
}
func (*partialBody) Close() error { return nil }

func TestBatchCapture_PartialResponseIsRetained(t *testing.T) {
	root := t.TempDir()
	client := sdkForTest(func(*http.Request) (*http.Response, error) {
		response := sdkResponse(200, "application/json", "")
		response.Body = &partialBody{}
		return response, nil
	})
	_, err := client.GetBatch(withBatchCapture(context.Background(), root, "synthetic", "batch_test"), "batch_test")
	if err == nil {
		t.Fatal("expected partial response to fail")
	}
	records := captureRecords(t, root)
	if len(records) != 1 || string(records[0].Body) != `{"id":"partial` || records[0].BatchID != "batch_test" || records[0].Status != 200 {
		t.Fatalf("unexpected captures: %+v", records)
	}
}

func TestBatchCapture_CreateAndGet(t *testing.T) {
	root := t.TempDir()
	create := `{"id":"batch_test","processing_status":"in_progress"}`
	get := `{"id":"batch_test","processing_status":"ended"}`
	client := sdkForTest(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			return sdkResponse(201, "application/json", create), nil
		}
		return sdkResponse(200, "application/json", get), nil
	})
	ctx := withBatchCapture(context.Background(), root, "synthetic", "")
	_, err := client.CreateBatch(ctx, []Request{{Model: "claude-sonnet-5-5", Effort: "medium", CustomID: "synthetic-1"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.GetBatch(withBatchCapture(ctx, root, "synthetic", "batch_test"), "batch_test")
	if err != nil {
		t.Fatal(err)
	}
	records := captureRecords(t, root)
	if len(records) != 2 {
		t.Fatalf("got %d captures", len(records))
	}
	seen := map[string]batchCaptureRecord{}
	for _, record := range records {
		seen[record.Operation] = record
	}
	if string(seen["create"].Body) != create || seen["create"].Status != 201 || string(seen["get"].Body) != get || seen["get"].BatchID != "batch_test" || seen["get"].Status != 200 {
		t.Fatalf("unexpected captures: %+v", records)
	}
}

type captureRepository struct {
	*memoryRepository
	root string
}

func (r *captureRepository) captureRoot() string { return r.root }

func TestBatchCapture_WriteAndCleanupFailures(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "ocr-check-batch-responses")
	writeErr := errors.New("synthetic write failure")
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	err := writeBatchCaptureWith(root, []byte("synthetic"), func(_ *os.File, _ []byte) error {
		if err := os.Chmod(dir, 0500); err != nil {
			t.Fatal(err)
		}
		return writeErr
	})
	if !errors.Is(err, writeErr) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected write and cleanup errors, got %v", err)
	}
}

func TestBatchCapture_WriteFailureKeepsPreparing(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ocr-check-batch-responses"), []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	repo := &captureRepository{memoryRepository: &memoryRepository{}, root: root}
	client := sdkForTest(func(*http.Request) (*http.Response, error) {
		return sdkResponse(200, "application/json", `{"id":"batch_test"}`), nil
	})
	runner := Runner{Client: client, Repository: repo, Now: time.Now}
	group := []prepared{{doc: Document{Entry: store.OcrText{ID: 1}}, request: Request{Model: "claude-sonnet-5-5", Effort: "medium"}, worst: 1}}
	err := runner.submit(context.Background(), group, Options{Batch: true}, &Summary{})
	var captureErr *captureWriteError
	if !errors.As(err, &captureErr) || len(repo.attempts) != 1 || repo.attempts[0].State != "preparing" {
		t.Fatalf("attempts=%+v err=%v", repo.attempts, err)
	}
}
