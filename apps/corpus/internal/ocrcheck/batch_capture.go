package ocrcheck

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

const batchCaptureDir = "ocr-check-batch-responses"

type captureKey struct{}

type batchCapture struct {
	Root         string
	SubmissionID string
	BatchID      string
}

type batchCaptureRecord struct {
	Operation    string   `json:"operation"`
	SubmissionID string   `json:"submission_id"`
	BatchID      string   `json:"batch_id,omitempty"`
	CustomIDs    []string `json:"custom_ids,omitempty"`
	Status       int      `json:"http_status"`
	Body         []byte   `json:"body"`
}

type captureWriteError struct{ err error }

func (e *captureWriteError) Error() string { return "store OCR batch response: " + e.err.Error() }
func (e *captureWriteError) Unwrap() error { return e.err }

func (r *Runner) batchCaptureContext(ctx context.Context, submissionID, batchID string) (context.Context, error) {
	if _, ok := r.Client.(*SDKClient); !ok {
		return ctx, nil
	}
	repo, ok := r.Repository.(interface{ captureRoot() string })
	if !ok || repo.captureRoot() == "" {
		return ctx, &captureWriteError{fmt.Errorf("OCR repository root is required")}
	}
	return withBatchCapture(ctx, repo.captureRoot(), submissionID, batchID), nil
}

func withBatchCapture(ctx context.Context, root, submissionID, batchID string) context.Context {
	return context.WithValue(ctx, captureKey{}, batchCapture{Root: root, SubmissionID: submissionID, BatchID: batchID})
}

func validateCaptureContext(ctx context.Context, batchID string) error {
	capture, ok := ctx.Value(captureKey{}).(batchCapture)
	if !ok || capture.Root == "" || capture.SubmissionID == "" || capture.BatchID != batchID {
		return &captureWriteError{fmt.Errorf("capture identity is required")}
	}
	return nil
}

func saveBatchCapture(ctx context.Context, record batchCaptureRecord) error {
	capture, ok := ctx.Value(captureKey{}).(batchCapture)
	if !ok || capture.Root == "" || capture.SubmissionID == "" {
		return &captureWriteError{fmt.Errorf("capture identity is required")}
	}
	record.SubmissionID = capture.SubmissionID
	record.BatchID = capture.BatchID
	if record.Body == nil {
		record.Body = []byte{}
	}
	data, err := json.Marshal(record)
	if err != nil {
		return &captureWriteError{err}
	}
	if err = writeBatchCapture(capture.Root, data); err != nil {
		return &captureWriteError{err}
	}
	return nil
}

func writeBatchCapture(root string, data []byte) error {
	return writeBatchCaptureWith(root, data, func(f *os.File, data []byte) error {
		_, err := f.Write(data)
		return err
	})
}

func writeBatchCaptureWith(root string, data []byte, write func(*os.File, []byte) error) (result error) {
	dir := filepath.Join(root, batchCaptureDir)
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("OCR batch capture directory is not private")
	}
	if err = syncCaptureDir(root); err != nil {
		return err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".capture-")
	if err != nil {
		return err
	}
	defer func() {
		cleanupErr := os.Remove(f.Name())
		if cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
			result = errors.Join(result, fmt.Errorf("remove temporary OCR capture: %w", cleanupErr))
		}
	}()
	err = write(f, data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Link(f.Name(), filepath.Join(dir, hex.EncodeToString(id[:])+".json")); err != nil {
		return err
	}
	if err = os.Remove(f.Name()); err != nil {
		return err
	}
	return syncCaptureDir(dir)
}

func syncCaptureDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	err = dir.Sync()
	closeErr := dir.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (d *Database) PublishCreateCapture(ctx context.Context, w ContractWriter, submission, captureID, account string, raw batchapi.RawResponse, now time.Time) (CreateOutcome, error) {
	catalog, err := d.SubmissionCatalog(ctx, submission)
	if err != nil {
		return CreateOutcome{}, err
	}
	c := batchapi.CaptureFromResponse(submission, captureID, "create", account, raw)
	for _, id := range catalog.CustomIDs {
		c.Requests = append(c.Requests, batchapi.CapturedRequest{CustomID: id})
	}
	published, err := batchapi.PublishResponseCapture(d.root, batchCaptureDir, c, batchapi.OCRCaptures)
	if errors.Is(err, batchapi.ErrCaptureTooLarge) {
		outcome := CreateOutcome{Disposition: "interrupted", Reason: "capture_too_large"}
		return outcome, errors.Join(err, d.CloseBatchCall(ctx, w, captureID, "interrupted", "", outcome.Reason))
	}
	if err != nil {
		return CreateOutcome{}, &captureWriteError{err}
	}
	return d.ApplyCreateCapture(ctx, w, published, now)
}
