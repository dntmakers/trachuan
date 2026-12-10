package ocrcheck

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"github.com/jackc/pgx/v5"
)

type Contract interface {
	Version2() bool
}

type responseClient interface {
	AccountFingerprint() string
	CreateResponse(context.Context, []Request) (batchapi.RawResponse, error)
	GetResponse(context.Context, string) (batchapi.RawResponse, error)
}

type invocationGuard interface {
	Contract
	ProviderGuard
	ContractWriter
}

type workshopAlive interface {
	Alive(context.Context) error
}

type WorkshopGuard struct {
	Invocation invocationGuard
	Workshop   workshopAlive
}

func (g WorkshopGuard) Version2() bool { return g.Invocation.Version2() }

func (g WorkshopGuard) CheckProviderCall(ctx context.Context, tokenCount bool) error {
	if !tokenCount {
		if err := g.alive(ctx); err != nil {
			return err
		}
	}
	return g.Invocation.CheckProviderCall(ctx, tokenCount)
}

func (g WorkshopGuard) WriteTx(ctx context.Context, db batchapi.TxStarter, fn func(pgx.Tx) error) error {
	if err := g.alive(ctx); err != nil {
		return err
	}
	return g.Invocation.WriteTx(ctx, db, fn)
}

func (g WorkshopGuard) alive(ctx context.Context) error {
	if err := g.Workshop.Alive(ctx); err != nil {
		return fmt.Errorf("%w: %w", &batchapi.ContractError{Code: batchapi.CodeLockLost}, err)
	}
	return nil
}

func refusedCall(err error) bool {
	var contract *batchapi.ContractError
	return errors.As(err, &contract)
}

func gateMissing(detail string) error {
	return fmt.Errorf("%w: %s", &batchapi.ContractError{Code: batchapi.CodeGateMissing}, detail)
}

func (r *Runner) version2() bool { return r.Contract != nil && r.Contract.Version2() }

func (r *Runner) journal() (*Database, error) {
	d, ok := r.Repository.(*Database)
	if !ok || d.contract == nil {
		return nil, fmt.Errorf("the OCR batch response contract needs the guarded workshop database")
	}
	return d, nil
}

func (r *Runner) prepareContract(ctx context.Context, o Options, s *Summary) error {
	if r.Contract == nil {
		return nil
	}
	d, err := r.journal()
	if err != nil {
		return err
	}
	if !r.Contract.Version2() {
		s.Notices, err = d.requireNoVersion2Evidence(ctx)
		return err
	}
	scan, err := d.ScanCaptures(ctx)
	if err != nil {
		return err
	}
	r.scan = &scan
	if o.DryRun {
		return nil
	}
	return r.replay(ctx, d, scan)
}

func (r *Runner) replay(ctx context.Context, d *Database, scan CaptureScan) error {
	for _, name := range scan.Temporary {
		if err := os.Remove(filepath.Join(d.root, batchCaptureDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove unpublished OCR capture: %w", err)
		}
	}
	ids := make([]string, 0, len(scan.Submissions))
	for id := range scan.Submissions {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		entry := scan.Submissions[id]
		for _, call := range entry.Unpublished {
			if err := d.CloseBatchCall(ctx, d.contract, call.CaptureID, "interrupted", "", "not_published"); err != nil {
				return err
			}
		}
		for _, ref := range entry.Pending {
			if err := r.applyPending(ctx, d, entry, ref); err != nil {
				return err
			}
		}
	}
	return nil
}

func readPending(d *Database, ref CaptureRef) (batchapi.ResponseCapture, error) {
	c, err := batchapi.ReadResponseCapture(d.root, ref.Path, batchapi.OCRCaptures)
	if err != nil {
		return c, err
	}
	if c.SHA256 != ref.SHA256 {
		return c, fmt.Errorf("OCR batch capture %s changed after discovery", ref.CaptureID)
	}
	return c, nil
}

func (r *Runner) applyPending(ctx context.Context, d *Database, entry *ScannedSubmission, ref CaptureRef) error {
	c, err := readPending(d, ref)
	if err != nil {
		return err
	}
	switch {
	case c.Operation == "create":
		_, err = d.ApplyCreateCapture(ctx, d.contract, c, r.Now())
		return err
	case entry.Replay != nil && entry.Replay.BindingPending:
		_, err = d.ApplyCandidateGet(ctx, d.contract, c, nil, r.Now())
		return err
	}
	outcome, err := d.ApplyGetCapture(ctx, d.contract, c, r.Now())
	if err != nil && outcome.Disposition == "unusable" {
		return nil
	}
	return err
}

func (r *Runner) submitJournal(ctx context.Context, group []prepared, o Options, s *Summary) error {
	d, err := r.journal()
	if err != nil {
		return err
	}
	client, ok := r.Client.(responseClient)
	if !ok || !validAccountFingerprint(client.AccountFingerprint()) {
		return fmt.Errorf("the OCR provider client cannot write batch response format 2")
	}
	account := client.AccountFingerprint()
	journaled := *r
	journaled.Repository = journalBegin{Database: d, account: account}
	attempts, err := journaled.begin(ctx, group, o)
	if err != nil {
		return err
	}
	submission := attempts[0].SubmissionID
	for _, a := range attempts {
		s.CostMicroUSD += a.Usage.charge()
	}
	call, err := d.AllocateCreateCall(ctx, d.contract, submission)
	if err != nil {
		return err
	}
	requests := make([]Request, len(group))
	for i, p := range group {
		requests[i] = p.request
		requests[i].CustomID = customID(attempts[i])
	}
	raw, callErr := client.CreateResponse(ctx, requests)
	if refusedCall(callErr) {
		return callErr
	}
	outcome, err := d.PublishCreateCapture(ctx, d.contract, submission, call, account, raw, r.Now())
	for i, a := range attempts {
		u := Usage{Input: group[i].inputTokens, ReservationMicroUSD: a.Usage.ReservationMicroUSD}
		switch {
		case err == nil && outcome.Disposition == "applied":
			s.record(group[i].doc, group[i].pages, u, "submitted")
			s.Submitted++
		case err == nil && outcome.Disposition == "rejected":
			s.CostMicroUSD -= a.Usage.charge()
			s.Failed++
			s.record(group[i].doc, group[i].pages, Usage{APIErrorType: providerErrorType(string(raw.Body))}, "api_error")
		default:
			s.record(group[i].doc, group[i].pages, u, "uncertain:api_error")
		}
	}
	switch {
	case err != nil:
		return err
	case outcome.Disposition == "rejected":
		return &APIError{Reason: "api_error", Status: raw.Status, RequestID: raw.RequestID, Class: "http_status"}
	case outcome.Disposition != "applied":
		return fmt.Errorf("OCR batch Create for submission %s established no receipt (%s); its reservations stay until --reconcile", submission, outcome.Reason)
	}
	return nil
}

type journalBegin struct {
	*Database
	account string
}

func (j journalBegin) Begin(ctx context.Context, intents []Intent, checker, mode, submission string, now time.Time) ([]Attempt, error) {
	if mode != "batch" {
		return nil, fmt.Errorf("a journaled OCR submission must be a batch")
	}
	return j.BeginBatch(ctx, intents, checker, submission, j.account, now)
}

func (r *Runner) pollJournal(ctx context.Context, batch string, group []Attempt) (bool, error) {
	d, err := r.journal()
	if err != nil {
		return false, err
	}
	submission := group[0].SubmissionID
	replay, found, err := d.BatchReplay(ctx, submission)
	if err != nil {
		return false, err
	}
	if !found {
		return false, fmt.Errorf("OCR batch submission %s has no replay record and blocks new work; use --reconcile", submission)
	}
	if replay.BindingPending || replay.ProviderJobID != batch {
		return false, fmt.Errorf("OCR batch submission %s has no verified receipt for its batch; use --reconcile", submission)
	}
	client, ok := r.Client.(responseClient)
	if !ok {
		return false, fmt.Errorf("the OCR provider client cannot write batch response format 2")
	}
	if client.AccountFingerprint() != replay.AccountFingerprint {
		return false, fmt.Errorf("OCR batch submission %s belongs to another provider account", submission)
	}
	if replay.ProcessingStatus == "ended" {
		return true, nil
	}
	call, sequence, err := d.AllocateGetCall(ctx, d.contract, submission)
	if err != nil {
		return false, err
	}
	raw, callErr := client.GetResponse(ctx, batch)
	if refusedCall(callErr) {
		return false, callErr
	}
	outcome, err := d.PublishGetCapture(ctx, d.contract, submission, call, sequence, replay.AccountFingerprint, batch, raw, r.Now())
	if err != nil {
		return false, err
	}
	return outcome.ProcessingStatus == "ended", nil
}

func (r *Runner) abandonBlocked(ctx context.Context, submission string) error {
	d, err := r.journal()
	if err != nil {
		return err
	}
	blocked := fmt.Errorf("OCR submission %s has a captured 2xx or oversized Create or a binding candidate; use --reconcile, never --abandon", submission)
	if r.scan != nil && r.scan.Submissions[submission] != nil {
		for _, h := range r.scan.Submissions[submission].Historical {
			if h.Operation == "create" && h.Status >= 200 && h.Status < 300 {
				return blocked
			}
		}
	}
	if replay, found, replayErr := d.BatchReplay(ctx, submission); replayErr != nil {
		return replayErr
	} else if found && replay.CandidateJobID != "" {
		return blocked
	}
	calls, err := d.BatchCalls(ctx, submission)
	if err != nil {
		return err
	}
	for _, call := range calls {
		switch {
		case call.Operation != "create":
		case call.Disposition == "pending" || call.Reason == "capture_too_large":
			return blocked
		case call.Disposition == "applied" || call.Disposition == "unusable":
			c, readErr := batchapi.ReadResponseCapture(d.root, filepath.Join(batchCaptureDir, call.CaptureID+".json"), batchapi.OCRCaptures)
			if readErr != nil {
				return readErr
			}
			if c.SHA256 != call.CaptureSHA256 {
				return fmt.Errorf("OCR batch capture %s differs from its recorded digest", call.CaptureID)
			}
			if c.Status >= 200 && c.Status < 300 {
				return blocked
			}
		}
	}
	return nil
}
