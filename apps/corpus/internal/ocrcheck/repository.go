package ocrcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/ocrstore"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Database struct {
	pool     *pgxpool.Pool
	root     string
	contract ContractWriter
}

func NewGuardedDatabase(pool *pgxpool.Pool, root string, w ContractWriter) *Database {
	return &Database{pool: pool, root: root, contract: w}
}

var errUnguardedWrite = errors.New("OCR check writes require the batch response invocation")

func (d *Database) write(ctx context.Context, fn func(pgx.Tx) error) error {
	if d.contract == nil {
		return errUnguardedWrite
	}
	return d.contract.WriteTx(ctx, d.pool, fn)
}

func (d *Database) captureRoot() string { return d.root }

func (d *Database) Open(ctx context.Context, checker string) ([]Attempt, error) {
	rows, err := store.New(d.pool).ListOpenOCRCheckAttempts(ctx, checker)
	if err != nil {
		return nil, fmt.Errorf("list open OCR attempts: %w", err)
	}
	result := make([]Attempt, len(rows))
	for i, v := range rows {
		a := Attempt{ID: v.ID, EntryID: v.OcrTextID, Checker: v.CheckerID, Mode: v.Mode, SubmissionID: v.SubmissionID, State: v.State, Reason: v.Reason, CreatedAt: v.CreatedAt}
		if v.BatchID != nil {
			a.BatchID = *v.BatchID
		}
		if err = json.Unmarshal(v.Usage, &a.Usage); err != nil {
			return nil, fmt.Errorf("invalid OCR intent usage")
		}
		if !a.Usage.Final && a.Usage.ReservationMicroUSD <= 0 {
			return nil, fmt.Errorf("open OCR attempt has no durable reservation; operator resolution required")
		}
		result[i] = a
	}
	return result, nil
}

func (d *Database) Spent(ctx context.Context, checker string) (int64, error) {
	rows, err := store.New(d.pool).SumOCRCheckUsage(ctx, checker)
	if err != nil {
		return 0, fmt.Errorf("read OCR usage: %w", err)
	}
	var total int64
	for _, data := range rows {
		var u Usage
		if err = json.Unmarshal(data, &u); err != nil {
			return 0, fmt.Errorf("invalid stored OCR usage")
		}
		if err = u.priceError(); err != nil {
			return 0, err
		}
		total += u.charge()
	}
	open, err := d.Open(ctx, checker)
	if err != nil {
		return 0, err
	}
	for _, a := range open {
		if a.State == "submitted" {
			total += a.Usage.charge()
		}
	}
	return total, nil
}

func (d *Database) Completed(ctx context.Context, id int64, checker string) (bool, error) {
	_, err := store.New(d.pool).GetOCRCheck(ctx, store.GetOCRCheckParams{OcrTextID: id, CheckerID: checker})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read completed OCR check: %w", err)
	}
	return true, nil
}

func (d *Database) RetryState(ctx context.Context, id int64, checker string) (int, bool, error) {
	rows, err := store.New(d.pool).ListOCRCheckAttemptHistory(ctx, store.ListOCRCheckAttemptHistoryParams{OcrTextID: id, CheckerID: checker})
	if err != nil {
		return 0, false, fmt.Errorf("read OCR attempt history: %w", err)
	}
	count := 0
	latestUnbilled := false
	for i, row := range rows {
		if row.State != "failed" {
			continue
		}
		var usage Usage
		if err = json.Unmarshal(row.Usage, &usage); err != nil {
			return 0, false, fmt.Errorf("invalid stored OCR usage: %w", err)
		}
		billed := usage.CostMicroUSD > 0 || usage.Input > 0
		if billed {
			count++
		} else if i == 0 && preRequestFailure(row.Reason) {
			latestUnbilled = true
		}
	}
	return count, latestUnbilled, nil
}

func (d *Database) Begin(ctx context.Context, intents []Intent, checker, mode, submission string, now time.Time) ([]Attempt, error) {
	var attempts []Attempt
	err := d.write(ctx, func(tx pgx.Tx) error {
		var insertErr error
		attempts, insertErr = insertAttempts(ctx, store.New(tx), intents, checker, mode, submission, now)
		return insertErr
	})
	if err != nil {
		return nil, err
	}
	return attempts, nil
}

func (d *Database) BeginBatch(ctx context.Context, intents []Intent, checker, submission, account string, now time.Time) ([]Attempt, error) {
	var attempts []Attempt
	err := d.write(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		var err error
		if attempts, err = insertAttempts(ctx, q, intents, checker, "batch", submission, now); err != nil {
			return err
		}
		catalog, err := submissionCatalogFrom(ctx, q, submission)
		if err != nil {
			return err
		}
		return insertBatchReplay(ctx, q, catalog, account)
	})
	if err != nil {
		return nil, err
	}
	return attempts, nil
}

func insertAttempts(ctx context.Context, q *store.Queries, intents []Intent, checker, mode, submission string, now time.Time) ([]Attempt, error) {
	attempts := make([]Attempt, 0, len(intents))
	for _, intent := range intents {
		entry := intent.Entry
		id, err := q.InsertOCRCheckAttempt(ctx, store.InsertOCRCheckAttemptParams{OcrTextID: entry.ID, CheckerID: checker, Mode: mode, SubmissionID: submission})
		if err != nil {
			return nil, fmt.Errorf("insert OCR intent: %w", err)
		}
		usage, err := json.Marshal(intent.Usage)
		if err != nil {
			return nil, fmt.Errorf("encode OCR reservation: %w", err)
		}
		n, err := q.FinishOCRCheckAttempt(ctx, store.FinishOCRCheckAttemptParams{ID: id, State: "preparing", Usage: usage})
		if err = changed(n, err); err != nil {
			return nil, err
		}
		attempts = append(attempts, Attempt{ID: id, EntryID: entry.ID, Checker: checker, Mode: mode, SubmissionID: submission, State: "preparing", CreatedAt: now, Usage: intent.Usage})
	}
	return attempts, nil
}

func (d *Database) Submitted(ctx context.Context, submission, batch string) error {
	if c, ok := d.contract.(Contract); ok && c.Version2() {
		return fmt.Errorf("under batch response format 2 a batch id attaches only through the journal reducers")
	}
	var id *string
	if batch != "" {
		id = &batch
	}
	return d.write(ctx, func(tx pgx.Tx) error {
		n, err := store.New(tx).MarkOCRCheckAttemptsSubmitted(ctx, store.MarkOCRCheckAttemptsSubmittedParams{SubmissionID: submission, BatchID: id})
		return changed(n, err)
	})
}

func (d *Database) Uncertain(ctx context.Context, submission string) error {
	return d.write(ctx, func(tx pgx.Tx) error {
		n, err := store.New(tx).MarkOCRCheckAttemptsUncertain(ctx, store.MarkOCRCheckAttemptsUncertainParams{SubmissionID: &submission, Reason: "api_error"})
		return changed(n, err)
	})
}

func (d *Database) UncertainWithError(ctx context.Context, attempts []Attempt, metadata Usage) error {
	return d.write(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		for _, a := range attempts {
			u := a.Usage
			u.ErrorClass, u.ErrorType, u.APIErrorType = metadata.ErrorClass, metadata.ErrorType, metadata.APIErrorType
			data, encodeErr := json.Marshal(u)
			if encodeErr != nil {
				return fmt.Errorf("encode uncertain OCR usage: %w", encodeErr)
			}
			n, updateErr := q.FinishOCRCheckAttempt(ctx, store.FinishOCRCheckAttemptParams{ID: a.ID, State: "uncertain", Reason: "api_error", Usage: data})
			if updateErr = changed(n, updateErr); updateErr != nil {
				return updateErr
			}
		}
		return nil
	})
}

func (d *Database) Abandon(ctx context.Context, submission string) error {
	return d.write(ctx, func(tx pgx.Tx) error {
		n, err := store.New(tx).AbandonOCRCheckAttempts(ctx, submission)
		return changed(n, err)
	})
}

func (d *Database) Finish(ctx context.Context, a Attempt, entry store.OcrText, u Usage, result *ocrstore.CheckResult, reason string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	state := "failed"
	if !u.Final && u.ReservationMicroUSD > 0 {
		state = "uncertain"
	}
	var data []byte
	if result != nil {
		if !u.Final {
			return fmt.Errorf("completed check requires final usage")
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return fmt.Errorf("encode OCR result: %w", err)
		}
		data = encoded
		state = "complete"
	}
	usage, err := json.Marshal(u)
	if err != nil {
		return fmt.Errorf("encode OCR usage: %w", err)
	}
	return d.write(ctx, func(tx pgx.Tx) error {
		if result != nil {
			if _, putErr := ocrstore.Open(d.root, tx).PutCheck(ctx, entry, a.Checker, data, int32(len(result.Items)), true); putErr != nil {
				return putErr
			}
		}
		n, updateErr := store.New(tx).FinishOCRCheckAttempt(ctx, store.FinishOCRCheckAttemptParams{ID: a.ID, State: state, Reason: reason, Usage: usage})
		return changed(n, updateErr)
	})
}

func changed(n int64, err error) error {
	if err != nil {
		return fmt.Errorf("update OCR attempt: %w", err)
	}
	if n < 1 {
		return fmt.Errorf("OCR attempt state changed concurrently")
	}
	return nil
}
