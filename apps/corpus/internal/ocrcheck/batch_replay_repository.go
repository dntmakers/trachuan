package ocrcheck

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

type ContractWriter interface {
	WriteTx(context.Context, batchapi.TxStarter, func(pgx.Tx) error) error
}

type BatchReplay struct {
	SubmissionID       string
	AttemptIDs         []int64
	AccountFingerprint string
	ProviderJobID      string
	ProviderCreatedAt  time.Time
	CreateCaptureID    string
	CandidateJobID     string
	ProcessingStatus   string
	LastProcessedGet   int64
	LastAppliedGet     int64
	BindingPending     bool
}

type BatchCall struct {
	CaptureID     string
	SubmissionID  string
	Operation     string
	GetSequence   int64
	Disposition   string
	CaptureSHA256 string
	AppliedAt     time.Time
	Reason        string
}

var ErrSubmissionNotFound = errors.New("OCR batch submission has no attempts")

type submissionCatalog struct {
	SubmissionID string
	Checker      string
	BatchID      string
	Members      []Attempt
	CustomIDs    []string
}

func newSubmissionCatalog(submission string, members []Attempt) (submissionCatalog, error) {
	c := submissionCatalog{SubmissionID: submission, Members: members, CustomIDs: make([]string, len(members))}
	if len(members) == 0 {
		return c, fmt.Errorf("%w: %s", ErrSubmissionNotFound, submission)
	}
	c.Checker = members[0].Checker
	entries := map[int64]bool{}
	for i, m := range members {
		if m.SubmissionID != submission || m.Checker != c.Checker || m.Mode != "batch" || entries[m.EntryID] || (i > 0 && m.ID <= members[i-1].ID) {
			return c, fmt.Errorf("OCR batch submission %s has inconsistent membership", submission)
		}
		if m.BatchID != "" {
			if c.BatchID != "" && c.BatchID != m.BatchID {
				return c, fmt.Errorf("OCR batch submission %s has conflicting batch identities", submission)
			}
			c.BatchID = m.BatchID
		}
		entries[m.EntryID] = true
		c.CustomIDs[i] = customID(m)
	}
	return c, nil
}

func (c submissionCatalog) attemptIDs() []int64 {
	ids := make([]int64, len(c.Members))
	for i, m := range c.Members {
		ids[i] = m.ID
	}
	return ids
}

func (c submissionCatalog) matches(r BatchReplay) error {
	if r.SubmissionID != c.SubmissionID || !slices.Equal(r.AttemptIDs, c.attemptIDs()) {
		return fmt.Errorf("OCR batch submission %s membership differs from its replay record", c.SubmissionID)
	}
	return nil
}

func (d *Database) SubmissionCatalog(ctx context.Context, submission string) (submissionCatalog, error) {
	return submissionCatalogFrom(ctx, store.New(d.pool), submission)
}

func submissionCatalogFrom(ctx context.Context, q *store.Queries, submission string) (submissionCatalog, error) {
	rows, err := q.ListOCRCheckSubmissionAttempts(ctx, submission)
	if err != nil {
		return submissionCatalog{}, fmt.Errorf("list OCR batch submission members: %w", err)
	}
	members := make([]Attempt, len(rows))
	for i, v := range rows {
		members[i] = Attempt{ID: v.ID, EntryID: v.OcrTextID, Checker: v.CheckerID, Mode: v.Mode, SubmissionID: v.SubmissionID, State: v.State, Reason: v.Reason, CreatedAt: v.CreatedAt}
		if v.BatchID != nil {
			members[i].BatchID = *v.BatchID
		}
		if err = json.Unmarshal(v.Usage, &members[i].Usage); err != nil {
			return submissionCatalog{}, fmt.Errorf("invalid OCR intent usage")
		}
	}
	return newSubmissionCatalog(submission, members)
}

func (d *Database) BatchReplay(ctx context.Context, submission string) (BatchReplay, bool, error) {
	rows, err := store.New(d.pool).GetOCRCheckBatchReplay(ctx, submission)
	if err != nil {
		return BatchReplay{}, false, fmt.Errorf("read OCR batch replay: %w", err)
	}
	if len(rows) == 0 {
		return BatchReplay{}, false, nil
	}
	return batchReplay(rows[0]), true, nil
}

func (d *Database) BatchReplays(ctx context.Context) ([]BatchReplay, error) {
	rows, err := store.New(d.pool).ListOCRCheckBatchReplays(ctx)
	if err != nil {
		return nil, fmt.Errorf("list OCR batch replays: %w", err)
	}
	result := make([]BatchReplay, len(rows))
	for i, v := range rows {
		result[i] = batchReplay(v)
	}
	return result, nil
}

func (d *Database) BatchCalls(ctx context.Context, submission string) ([]BatchCall, error) {
	rows, err := store.New(d.pool).ListOCRCheckBatchCalls(ctx, submission)
	if err != nil {
		return nil, fmt.Errorf("list OCR batch calls: %w", err)
	}
	return batchCalls(rows), nil
}

func (d *Database) AllBatchCalls(ctx context.Context) ([]BatchCall, error) {
	rows, err := store.New(d.pool).ListAllOCRCheckBatchCalls(ctx)
	if err != nil {
		return nil, fmt.Errorf("list OCR batch calls: %w", err)
	}
	return batchCalls(rows), nil
}

func (d *Database) AdoptBatchReplay(ctx context.Context, w ContractWriter, submission, account string) (BatchReplay, error) {
	var adopted BatchReplay
	err := w.WriteTx(ctx, d.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		c, err := submissionCatalogFrom(ctx, q, submission)
		if err != nil {
			return err
		}
		if err = insertBatchReplay(ctx, q, c, account); err != nil {
			return err
		}
		row, err := q.LockOCRCheckBatchReplay(ctx, submission)
		adopted = batchReplay(row)
		return err
	})
	return adopted, err
}

func insertBatchReplay(ctx context.Context, q *store.Queries, c submissionCatalog, account string) error {
	if !validAccountFingerprint(account) {
		return fmt.Errorf("OCR batch account identity is invalid")
	}
	err := q.InsertOCRCheckBatchReplay(ctx, store.InsertOCRCheckBatchReplayParams{SubmissionID: c.SubmissionID, AttemptIds: c.attemptIDs(), AccountFingerprint: account})
	if err != nil {
		return fmt.Errorf("record OCR batch replay: %w", err)
	}
	return nil
}

func (d *Database) AllocateCreateCall(ctx context.Context, w ContractWriter, submission string) (string, error) {
	id, err := batchapi.NewCaptureID()
	if err != nil {
		return "", err
	}
	err = d.batchReplayTx(ctx, w, submission, func(q *store.Queries, r BatchReplay) error {
		if !r.BindingPending || r.CreateCaptureID != "" {
			return fmt.Errorf("OCR batch submission %s already has a Create call", submission)
		}
		if insertErr := q.InsertOCRCheckBatchCall(ctx, store.InsertOCRCheckBatchCallParams{CaptureID: id, SubmissionID: submission, Operation: "create"}); insertErr != nil {
			return fmt.Errorf("allocate OCR batch Create call: %w", insertErr)
		}
		n, setErr := q.SetOCRCheckBatchCreateCapture(ctx, store.SetOCRCheckBatchCreateCaptureParams{CreateCaptureID: id, SubmissionID: submission})
		return journalChanged(n, setErr)
	})
	return id, err
}

func (d *Database) AllocateGetCall(ctx context.Context, w ContractWriter, submission string) (string, int64, error) {
	id, err := batchapi.NewCaptureID()
	if err != nil {
		return "", 0, err
	}
	var sequence int64
	err = d.batchReplayTx(ctx, w, submission, func(q *store.Queries, r BatchReplay) error {
		if r.ProviderJobID == "" && r.CandidateJobID == "" {
			return fmt.Errorf("OCR batch submission %s has no receipt or candidate to poll", submission)
		}
		next, nextErr := q.NextOCRCheckBatchGetSequence(ctx, submission)
		if nextErr != nil {
			return fmt.Errorf("allocate OCR batch Get sequence: %w", nextErr)
		}
		if next != r.LastProcessedGet+1 {
			return fmt.Errorf("OCR batch submission %s has an unprocessed earlier Get", submission)
		}
		sequence = next
		if nextErr = q.InsertOCRCheckBatchCall(ctx, store.InsertOCRCheckBatchCallParams{CaptureID: id, SubmissionID: submission, Operation: "get", GetSequence: &next}); nextErr != nil {
			return fmt.Errorf("allocate OCR batch Get call: %w", nextErr)
		}
		return nil
	})
	return id, sequence, err
}

func (d *Database) CloseBatchCall(ctx context.Context, w ContractWriter, captureID, disposition, captureSHA256, reason string) error {
	call, err := store.New(d.pool).GetOCRCheckBatchCall(ctx, captureID)
	if err != nil {
		return fmt.Errorf("read OCR batch call: %w", err)
	}
	return d.batchReplayTx(ctx, w, call.SubmissionID, func(q *store.Queries, r BatchReplay) error {
		locked, err := q.LockOCRCheckBatchCall(ctx, captureID)
		if err != nil {
			return fmt.Errorf("lock OCR batch call: %w", err)
		}
		var n int64
		switch {
		case disposition == "unusable" && validSHA256(captureSHA256):
			n, err = q.MarkOCRCheckBatchCallUnusable(ctx, store.MarkOCRCheckBatchCallUnusableParams{CaptureSha256: captureSHA256, Reason: reason, CaptureID: captureID})
		case disposition == "interrupted" && captureSHA256 == "":
			n, err = q.MarkOCRCheckBatchCallInterrupted(ctx, store.MarkOCRCheckBatchCallInterruptedParams{Reason: reason, CaptureID: captureID})
		default:
			return fmt.Errorf("invalid OCR batch call disposition")
		}
		if err = journalChanged(n, err); err != nil || locked.GetSequence == nil {
			return err
		}
		n, err = q.AdvanceOCRCheckBatchProcessed(ctx, store.AdvanceOCRCheckBatchProcessedParams{GetSequence: *locked.GetSequence, SubmissionID: r.SubmissionID})
		return journalChanged(n, err)
	})
}

func (d *Database) batchReplayTx(ctx context.Context, w ContractWriter, submission string, fn func(*store.Queries, BatchReplay) error) error {
	return w.WriteTx(ctx, d.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.LockOCRCheckBatchReplay(ctx, submission)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("OCR batch submission %s has no replay record", submission)
		}
		if err != nil {
			return fmt.Errorf("lock OCR batch replay: %w", err)
		}
		return fn(q, batchReplay(row))
	})
}

func batchReplay(v store.OcrCheckBatchReplay) BatchReplay {
	r := BatchReplay{SubmissionID: v.SubmissionID, AttemptIDs: v.AttemptIds, AccountFingerprint: v.AccountFingerprint, LastProcessedGet: v.LastProcessedGetSequence, LastAppliedGet: v.LastAppliedGetSequence, BindingPending: v.BindingPending}
	r.ProviderJobID, r.CreateCaptureID, r.CandidateJobID, r.ProcessingStatus = text(v.ProviderJobID), text(v.CreateCaptureID), text(v.CandidateJobID), text(v.ProcessingStatus)
	if v.ProviderCreatedAt != nil {
		r.ProviderCreatedAt = *v.ProviderCreatedAt
	}
	return r
}

func batchCalls(rows []store.OcrCheckBatchCall) []BatchCall {
	result := make([]BatchCall, len(rows))
	for i, v := range rows {
		result[i] = BatchCall{CaptureID: v.CaptureID, SubmissionID: v.SubmissionID, Operation: v.Operation, Disposition: v.Disposition, CaptureSHA256: text(v.CaptureSha256), Reason: v.Reason}
		if v.GetSequence != nil {
			result[i].GetSequence = *v.GetSequence
		}
		if v.AppliedAt != nil {
			result[i].AppliedAt = *v.AppliedAt
		}
	}
	return result
}

func journalChanged(n int64, err error) error {
	if err != nil {
		return fmt.Errorf("update OCR batch journal: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("OCR batch journal changed concurrently")
	}
	return nil
}

func text(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func validAccountFingerprint(v string) bool {
	b, err := hex.DecodeString(v)
	return err == nil && len(b) == 16 && strings.ToLower(v) == v
}

func validSHA256(v string) bool {
	b, err := hex.DecodeString(v)
	return err == nil && len(b) == 32 && strings.ToLower(v) == v
}
