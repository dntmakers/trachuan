package ocrcheck

import (
	"context"
	"fmt"
	"math"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/ocrstore"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

// ErrBudget means no further paid request fits the authorized ceiling.
const ErrBudget budgetError = "OCR check would exceed --max-usd; stopped before sending"

// maxBilledFailures implements the retry rule in docs/design/ocr-check.md, Running checks.
const maxBilledFailures = 2

type budgetError string

// Error reports that the next request exceeds the spend ceiling.
func (e budgetError) Error() string { return string(e) }

// Document binds a store entry to the run's fetched PDF and verified OCR text.
type Document struct {
	Entry        store.OcrText
	PDFPath      string
	Text         []byte
	ReadText     func() ([]byte, error)
	Key, PDFName string
}

// Attempt is durable intent before a paid request, or its terminal outcome.
type Attempt struct {
	ID, EntryID                                         int64
	Checker, Mode, SubmissionID, BatchID, State, Reason string
	CreatedAt                                           time.Time
	Usage                                               Usage
}

// Repository persists attempts and completed checks atomically.
type Repository interface {
	Lock(context.Context, string) (func(), error)
	Open(context.Context, string) ([]Attempt, error)
	Spent(context.Context, string) (int64, error)
	Completed(context.Context, int64, string) (bool, error)
	RetryState(context.Context, int64, string) (int, bool, error)
	Begin(context.Context, []Intent, string, string, string, time.Time) ([]Attempt, error)
	Submitted(context.Context, string, string) error
	Uncertain(context.Context, string) error
	UncertainWithError(context.Context, []Attempt, Usage) error
	Abandon(context.Context, string) error
	Finish(context.Context, Attempt, store.OcrText, Usage, *ocrstore.CheckResult, string) error
}

// Options identifies the versioned checker and authorized spend.
type Options struct {
	Entries                               []int64
	Model, Effort                         string
	LimitDocs, InFlight                   int
	CheckVersion                          int
	MaxUSD                                float64
	Batch, DryRun, Reconcile, RetryFailed bool
	Abandon                               string
}

// CheckerID binds the model, effort, instruction and schema versions.
func (o Options) CheckerID() string {
	n := o.CheckVersion
	if n == 0 {
		n = 2
	}
	return fmt.Sprintf("%s/%s/ocr-check-%d", o.Model, o.Effort, n)
}

// Validate rejects unsupported checker settings and recovery combinations.
func (o Options) Validate() error {
	if err := o.ValidateVersion(); err != nil {
		return err
	}
	if _, err := modelPrice(o.Model, o.Batch); err != nil {
		return err
	}
	switch o.Effort {
	case "low", "medium", "high", "xhigh", "max":
	default:
		return fmt.Errorf("unsupported OCR checker effort")
	}
	if o.LimitDocs < 0 || o.MaxUSD <= 0 || math.IsNaN(o.MaxUSD) || math.IsInf(o.MaxUSD, 0) || o.MaxUSD > 1e9 {
		return fmt.Errorf("a positive finite --max-usd is required; --limit-docs must be nonnegative")
	}
	if o.InFlight < 0 || o.InFlight > 8 || (o.InFlight != 0 && o.CheckVersion < 3) {
		return fmt.Errorf("--in-flight requires check version 3 or 4 and a value from 1 to 8")
	}
	if err := validateRecoveryOptions(o); err != nil {
		return err
	}
	return nil
}

// Summary counts completed, failed and submitted work and its estimated cost.
type Summary struct {
	Complete, Failed, Submitted, Estimated          int
	Pending, Attached, Abandoned, SkippedRetryLimit int
	CostMicroUSD, EstimateMicroUSD                  int64
	Documents                                       []DocumentSummary
	Notices                                         []string
}

// Runner applies versioned checks within the durable spend ceiling.
type Runner struct {
	Client        Client
	NewClient     func() (Client, error)
	Contract      Contract
	Renderer      Renderer
	JPEGRenderer  JPEGRenderer
	Repository    Repository
	CountPages    func(context.Context, []byte) (int, error)
	LoadDocuments func(context.Context) ([]Document, error)
	Now           func() time.Time
	batchBytes    int
	readJPEG      func(string) ([]byte, error)
	encodeJPEG    func([]byte) string
	scan          *CaptureScan
}

type prepared struct {
	doc          Document
	request      Request
	pages        int
	worst        int64
	inputTokens  int64
	rendering    *RenderStats
	requestBytes int
	batchSize    int
}

// Run collects earlier submissions before selecting any new paid work.
func (r *Runner) Run(ctx context.Context, docs []Document, o Options) (Summary, error) {
	summary, err := r.run(ctx, docs, o)
	if len(o.Entries) > 0 {
		reported := make(map[int64]bool, len(summary.Documents))
		for _, doc := range summary.Documents {
			reported[doc.EntryID] = true
		}
		for _, id := range o.Entries {
			if !reported[id] {
				summary.Documents = append(summary.Documents, DocumentSummary{EntryID: id, Outcome: "not_selected"})
				reported[id] = true
			}
		}
	}
	return summary, err
}

func (r *Runner) run(ctx context.Context, docs []Document, o Options) (Summary, error) {
	var summary Summary
	if err := o.Validate(); err != nil {
		return summary, err
	}
	if r.Now == nil {
		r.Now = time.Now
	}
	if !r.version2() {
		unlock, lockErr := r.Repository.Lock(ctx, o.CheckerID())
		if lockErr != nil {
			return summary, lockErr
		}
		defer unlock()
	}
	if err := r.prepareContract(ctx, o, &summary); err != nil {
		return summary, err
	}
	if r.Client == nil && r.NewClient != nil && o.Abandon == "" {
		client, clientErr := r.NewClient()
		if clientErr != nil {
			return summary, clientErr
		}
		r.Client = client
	}
	var err error
	if r.LoadDocuments != nil && !o.Reconcile && o.Abandon == "" {
		docs, err = r.LoadDocuments(ctx)
		if err != nil {
			return summary, fmt.Errorf("select OCR documents: %w", err)
		}
	}
	if !o.Reconcile && o.Abandon == "" {
		var preflightErr error
		if v, _ := o.version(); v.directOnly {
			if r.JPEGRenderer == nil {
				r.JPEGRenderer = &PopplerRenderer{}
			}
			preflightErr = r.JPEGRenderer.Preflight(ctx)
		} else {
			if r.Renderer == nil {
				r.Renderer = &PopplerRenderer{}
			}
			preflightErr = r.Renderer.Preflight(ctx)
		}
		if preflightErr != nil {
			return summary, preflightErr
		}
	}
	if r.CountPages == nil {
		r.CountPages = countPages
	}
	p, _ := modelPrice(o.Model, o.Batch)
	spent, err := r.Repository.Spent(ctx, o.CheckerID())
	if err != nil {
		return summary, fmt.Errorf("read OCR spend: %w", err)
	}
	summary.CostMicroUSD = spent
	skip := map[int64]bool{}
	if o.DryRun {
		open, openErr := r.Repository.Open(ctx, o.CheckerID())
		if openErr != nil {
			return summary, fmt.Errorf("read open OCR attempts: %w", openErr)
		}
		for _, a := range open {
			skip[a.EntryID] = true
			summary.Pending++
			summary.recordPending(a)
		}
	} else {
		pending, resumeErr := r.resume(ctx, docs, o, &summary, skip)
		if resumeErr != nil || pending || o.Reconcile || o.Abandon != "" {
			return summary, resumeErr
		}
	}
	docs = selectEntries(docs, o.Entries)
	ceiling := int64(math.Floor(o.MaxUSD * 1e6))
	if v, _ := o.version(); v.directOnly {
		err = r.runConcurrent(ctx, docs, o, &summary, skip, ceiling)
		return summary, err
	}
	reserved := summary.CostMicroUSD
	var group []prepared
	var size int
	flush := func() error {
		if len(group) == 0 {
			return nil
		}
		submitErr := r.submit(ctx, group, o, &summary)
		group = nil
		size = 0
		return submitErr
	}
	selected := 0
	for _, doc := range docs {
		if ctx.Err() != nil {
			return summary, safeError(ctx.Err())
		}
		if skip[doc.Entry.ID] {
			continue
		}
		skip[doc.Entry.ID] = true
		complete, checkErr := r.Repository.Completed(ctx, doc.Entry.ID, o.CheckerID())
		if checkErr != nil {
			return summary, fmt.Errorf("read OCR check state: %w", checkErr)
		}
		if complete {
			continue
		}
		if !o.RetryFailed {
			count, preRequest, retryErr := r.Repository.RetryState(ctx, doc.Entry.ID, o.CheckerID())
			if retryErr != nil {
				return summary, fmt.Errorf("read OCR retry state: %w", retryErr)
			}
			if count >= maxBilledFailures || preRequest {
				summary.SkippedRetryLimit++
				summary.record(doc, 0, Usage{}, "retry_limit")
				continue
			}
		}
		if o.LimitDocs > 0 && selected >= o.LimitDocs {
			break
		}
		selected++
		ready, reason := r.prepare(ctx, doc, o)
		if reason != "" {
			if !o.DryRun {
				if err = r.failPrepared(ctx, ready, o, reason); err != nil {
					return summary, err
				}
			}
			summary.Failed++
			summary.record(doc, ready.pages, Usage{}, reason)
			continue
		}
		tokens, countErr := r.Client.CountTokens(ctx, ready.request)
		if countErr != nil || tokens < 0 || tokens > 1_000_000_000 {
			u := errorUsage(countErr)
			u.Rendering = ready.rendering
			u.PDFPages = ready.pages
			u.RequestBytes = ready.requestBytes
			summary.record(doc, ready.pages, u, errorReason(countErr))
			if !o.DryRun {
				if err = r.failAttempt(ctx, doc, o, errorReason(countErr), u); err != nil {
					return summary, err
				}
				summary.Failed++
			}
			if o.DryRun {
				return summary, safeError(countErr)
			}
			continue
		}
		ready.inputTokens = tokens
		ready.worst = p.cost(Usage{Input: tokens, Output: maxOutputTokens})
		if ready.worst > ceiling-reserved {
			if err = flush(); err != nil {
				return summary, err
			}
			return summary, ErrBudget
		}
		if o.DryRun {
			summary.record(doc, ready.pages, Usage{Input: tokens, CostMicroUSD: ready.worst}, "estimated")
			summary.Estimated++
			summary.EstimateMicroUSD += ready.worst
			reserved += ready.worst
			continue
		}
		if !o.Batch {
			if err = r.direct(ctx, ready, o, &summary); err != nil {
				return summary, err
			}
			reserved = summary.CostMicroUSD
			continue
		}
		n := requestSize(ready.request)
		limit := 200_000_000
		if r.batchBytes > 0 {
			limit = r.batchBytes
		}
		if n+len(`{"requests":[]}`) > limit {
			if err = r.failPrepared(ctx, ready, o, "over_check_limit"); err != nil {
				return summary, err
			}
			summary.Failed++
			summary.record(doc, ready.pages, Usage{}, "over_check_limit")
			continue
		}
		if len(group) >= 100_000 || size+n+len(`{"requests":[]}`) > limit {
			if err = flush(); err != nil {
				return summary, err
			}
		}
		ready.batchSize = n
		group = append(group, ready)
		size += n
		reserved += ready.worst
	}
	return summary, flush()
}
