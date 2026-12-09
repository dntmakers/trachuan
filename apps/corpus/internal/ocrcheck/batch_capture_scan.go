package ocrcheck

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

type CaptureRef struct {
	CaptureID   string
	Operation   string
	GetSequence int64
	Path        string
	SHA256      string
}

type HistoricalCapture struct {
	CaptureID     string
	Operation     string
	Status        int
	ProviderJobID string
	ObservedBatch string
}

type ScannedSubmission struct {
	Catalog     submissionCatalog
	Replay      *BatchReplay
	Calls       []BatchCall
	Pending     []CaptureRef
	Unpublished []BatchCall
	Historical  []HistoricalCapture
}

type CaptureScan struct {
	Submissions map[string]*ScannedSubmission
	Temporary   []string
}

type captureScanner struct {
	d         *Database
	q         *store.Queries
	scan      CaptureScan
	calls     map[string]BatchCall
	published map[string]bool
	owner     map[string]string
}

func (d *Database) ScanCaptures(ctx context.Context) (CaptureScan, error) {
	s := captureScanner{d: d, q: store.New(d.pool), scan: CaptureScan{Submissions: map[string]*ScannedSubmission{}}, calls: map[string]BatchCall{}, published: map[string]bool{}, owner: map[string]string{}}
	if err := s.loadJournal(ctx); err != nil {
		return CaptureScan{}, err
	}
	if err := s.readFiles(ctx); err != nil {
		return CaptureScan{}, err
	}
	if err := s.checkCalls(); err != nil {
		return CaptureScan{}, err
	}
	return s.scan, nil
}

func (s *captureScanner) submission(ctx context.Context, id string) (*ScannedSubmission, error) {
	if found := s.scan.Submissions[id]; found != nil {
		return found, nil
	}
	catalog, err := submissionCatalogFrom(ctx, s.q, id)
	if errors.Is(err, ErrSubmissionNotFound) {
		return nil, fmt.Errorf("OCR batch capture names no submission %s", id)
	}
	if err != nil {
		return nil, err
	}
	entry := &ScannedSubmission{Catalog: catalog}
	if catalog.BatchID != "" {
		if err = s.claim(catalog.BatchID, id); err != nil {
			return nil, err
		}
	}
	s.scan.Submissions[id] = entry
	return entry, nil
}

func (s *captureScanner) claim(batch, submission string) error {
	if err := batchapi.RegisterBatchOwner(s.owner, batch, submission); err != nil {
		return fmt.Errorf("provider batch %s belongs to more than one submission", batch)
	}
	return nil
}

func (s *captureScanner) loadJournal(ctx context.Context) error {
	identities, err := s.q.ListOCRCheckBatchIdentities(ctx)
	if err != nil {
		return fmt.Errorf("list OCR batch identities: %w", err)
	}
	for _, v := range identities {
		if err = s.claim(v.BatchID, v.SubmissionID); err != nil {
			return err
		}
	}
	replays, err := s.d.BatchReplays(ctx)
	if err != nil {
		return err
	}
	calls, err := s.d.AllBatchCalls(ctx)
	if err != nil {
		return err
	}
	bySubmission := map[string][]BatchCall{}
	for _, c := range calls {
		s.calls[c.CaptureID] = c
		bySubmission[c.SubmissionID] = append(bySubmission[c.SubmissionID], c)
	}
	for i := range replays {
		r := replays[i]
		entry, err := s.submission(ctx, r.SubmissionID)
		if err != nil {
			return err
		}
		if err = entry.Catalog.matches(r); err != nil {
			return err
		}
		for _, batch := range []string{r.ProviderJobID, r.CandidateJobID} {
			if batch != "" {
				if err = s.claim(batch, r.SubmissionID); err != nil {
					return err
				}
			}
		}
		entry.Replay = &r
		entry.Calls = bySubmission[r.SubmissionID]
		if err = checkCursors(r, entry.Calls); err != nil {
			return err
		}
	}
	return nil
}

func checkCursors(r BatchReplay, calls []BatchCall) error {
	var processed, applied int64
	contiguous := true
	for _, c := range calls {
		if c.Operation != "get" {
			continue
		}
		if contiguous && c.Disposition != "pending" && c.GetSequence == processed+1 {
			processed = c.GetSequence
		} else {
			contiguous = false
		}
		if c.Disposition == "applied" {
			applied = max(applied, c.GetSequence)
		}
	}
	if processed != r.LastProcessedGet || applied != r.LastAppliedGet {
		return fmt.Errorf("OCR batch cursors of submission %s differ from the call journal", r.SubmissionID)
	}
	return nil
}

func (s *captureScanner) readFiles(ctx context.Context) error {
	entries, err := batchapi.ReadCaptureDirectory(s.d.root, batchCaptureDir)
	if err != nil {
		return fmt.Errorf("read OCR batch captures: %w", err)
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".capture-") {
			s.scan.Temporary = append(s.scan.Temporary, name)
			continue
		}
		id, ok := strings.CutSuffix(name, ".json")
		if !ok || !validAccountFingerprint(id) || !e.Type().IsRegular() {
			return fmt.Errorf("unrecognized OCR capture file %s", name)
		}
		path := filepath.Join(batchCaptureDir, name)
		c, err := batchapi.ReadResponseCapture(s.d.root, path, batchapi.OCRCaptures)
		if err != nil {
			return err
		}
		if err = s.place(ctx, c, path); err != nil {
			return err
		}
	}
	return nil
}

func (s *captureScanner) place(ctx context.Context, c batchapi.ResponseCapture, path string) error {
	entry, err := s.submission(ctx, c.IntentID)
	if err != nil {
		return err
	}
	observed := ""
	if c.Operation == "create" && c.Status >= 200 && c.Status < 300 {
		if batch, identified, identityErr := batchapi.ObservedBatchIdentity(c.Body); identityErr == nil && identified {
			if err = s.claim(batch, c.IntentID); err != nil {
				return err
			}
			observed = batch
		}
	}
	if c.Historical {
		if err = historicalAllowed(entry, c); err != nil {
			return err
		}
		entry.Historical = append(entry.Historical, HistoricalCapture{CaptureID: c.CaptureID, Operation: c.Operation, Status: c.Status, ProviderJobID: c.ProviderJobID, ObservedBatch: observed})
		return nil
	}
	if entry.Replay == nil {
		return fmt.Errorf("version-2 capture %s names submission %s without a replay record", c.CaptureID, c.IntentID)
	}
	call, ok := s.calls[c.CaptureID]
	if !ok {
		return fmt.Errorf("OCR batch capture %s has no allocated call", c.CaptureID)
	}
	if call.SubmissionID != c.IntentID || call.Operation != c.Operation || call.GetSequence != c.GetSequence || c.AccountFingerprint != entry.Replay.AccountFingerprint {
		return fmt.Errorf("OCR batch capture %s differs from its allocated call", c.CaptureID)
	}
	if c.Operation == "create" && !slices.Equal(capturedIDs(c), entry.Catalog.CustomIDs) {
		return fmt.Errorf("OCR batch capture %s differs from the frozen membership", c.CaptureID)
	}
	s.published[c.CaptureID] = true
	switch call.Disposition {
	case "pending":
		entry.Pending = append(entry.Pending, CaptureRef{CaptureID: c.CaptureID, Operation: c.Operation, GetSequence: c.GetSequence, Path: path, SHA256: c.SHA256})
	case "interrupted":
		return fmt.Errorf("OCR batch capture %s appeared for an interrupted call", c.CaptureID)
	default:
		if call.CaptureSHA256 != c.SHA256 {
			return fmt.Errorf("OCR batch capture %s differs from its recorded digest", c.CaptureID)
		}
	}
	return nil
}

func historicalAllowed(entry *ScannedSubmission, c batchapi.ResponseCapture) error {
	if entry.Replay == nil {
		return nil
	}
	if c.Operation == "get" && c.ProviderJobID != "" && c.ProviderJobID == entry.Catalog.BatchID {
		return nil
	}
	adopted := entry.Replay.CreateCaptureID == "" && !slices.ContainsFunc(entry.Calls, func(call BatchCall) bool { return call.Operation == "create" })
	if c.Operation == "create" && adopted && slices.Equal(capturedIDs(c), entry.Catalog.CustomIDs) && (c.AccountFingerprint == "" || c.AccountFingerprint == entry.Replay.AccountFingerprint) {
		return nil
	}
	return fmt.Errorf("unversioned capture %s on journaled submission %s is mixed-version corruption", c.CaptureID, c.IntentID)
}

func capturedIDs(c batchapi.ResponseCapture) []string {
	ids := make([]string, len(c.Requests))
	for i, r := range c.Requests {
		ids[i] = r.CustomID
	}
	return ids
}

func (s *captureScanner) checkCalls() error {
	for _, call := range s.calls {
		if s.published[call.CaptureID] {
			continue
		}
		switch call.Disposition {
		case "applied", "unusable":
			return fmt.Errorf("OCR batch call %s is %s without its capture", call.CaptureID, call.Disposition)
		case "pending":
			entry := s.scan.Submissions[call.SubmissionID]
			entry.Unpublished = append(entry.Unpublished, call)
		}
	}
	return nil
}
