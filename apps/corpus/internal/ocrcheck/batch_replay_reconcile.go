package ocrcheck

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
)

type discoveryClient interface {
	ListBatchesBounded(context.Context, time.Time, time.Time, int) ([]Batch, error)
	BatchResultIDs(context.Context, string, int64) ([]string, int64, error)
}

type unresolved struct {
	group   []Attempt
	replay  BatchReplay
	found   bool
	catalog submissionCatalog
}

func (u unresolved) window() (time.Time, time.Time) {
	created := u.catalog.createdAt()
	return created.Add(-time.Minute), created.Add(10 * time.Minute)
}

func (r *Runner) reconcileJournal(ctx context.Context, attempts []Attempt, s *Summary) error {
	d, err := r.journal()
	if err != nil {
		return err
	}
	client, ok := r.Client.(responseClient)
	discovery, listable := r.Client.(discoveryClient)
	if !ok || !listable || !validAccountFingerprint(client.AccountFingerprint()) {
		return fmt.Errorf("the OCR provider client cannot write batch response format 2")
	}
	work, errs := r.unresolvedSubmissions(ctx, d, attempts)
	if len(work) == 0 {
		return errors.Join(errs...)
	}
	after, before := work[0].window()
	for _, u := range work[1:] {
		start, end := u.window()
		after, before = minTime(after, start), maxTime(before, end)
	}
	listed, err := discovery.ListBatchesBounded(ctx, after, before, discoveryPages)
	switch {
	case errors.Is(err, errListingBound):
		return errors.Join(append(errs, fmt.Errorf("the provider batch listing exceeds %d pages of %d batches; operator reconciliation required", discoveryPages, batchapi.MaxListPageSize))...)
	case errors.Is(err, errListingOrder):
		return errors.Join(append(errs, fmt.Errorf("%w; operator reconciliation required", errListingOrder))...)
	}
	if err != nil {
		return errors.Join(append(errs, safeError(err))...)
	}
	finder := &batchFinder{client: discovery, listed: listed, ids: map[string][]string{}, budget: discoveryRunBytes}
	for _, u := range work {
		if err = r.bind(ctx, d, client, finder, u, s); err != nil {
			if refusedCall(err) {
				return errors.Join(append(errs, err)...)
			}
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *Runner) unresolvedSubmissions(ctx context.Context, d *Database, attempts []Attempt) ([]unresolved, []error) {
	groups := map[string][]Attempt{}
	for _, a := range attempts {
		if a.State == "uncertain" || a.State == "submitted" {
			groups[a.SubmissionID] = append(groups[a.SubmissionID], a)
		}
	}
	ids := make([]string, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var work []unresolved
	var errs []error
	for _, id := range ids {
		group := groups[id]
		if group[0].Mode != "batch" {
			if slices.ContainsFunc(group, func(a Attempt) bool { return a.State == "uncertain" }) {
				errs = append(errs, fmt.Errorf("uncertain direct OCR submission %s needs operator resolution; provider batch reconciliation cannot prove its spend", id))
			}
			continue
		}
		replay, found, err := d.BatchReplay(ctx, id)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if found && !replay.BindingPending {
			continue
		}
		catalog, err := d.SubmissionCatalog(ctx, id)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		work = append(work, unresolved{group: group, replay: replay, found: found, catalog: catalog})
	}
	return work, errs
}

func (r *Runner) bind(ctx context.Context, d *Database, client responseClient, finder *batchFinder, u unresolved, s *Summary) error {
	id, account := u.catalog.SubmissionID, client.AccountFingerprint()
	if u.found && u.replay.AccountFingerprint != account {
		return fmt.Errorf("OCR batch submission %s belongs to another provider account", id)
	}
	candidate, err := r.chooseCandidate(ctx, d, finder, u)
	if err != nil {
		return err
	}
	if candidate == "" {
		s.Pending += len(u.group)
		for _, a := range u.group {
			s.recordPending(a)
		}
		return nil
	}
	if u.replay.CandidateJobID == "" && !finder.shows(candidate) {
		return fmt.Errorf("OCR batch submission %s: this key's batch listing does not show batch %s in the submission's creation window; reconcile with the key that created it, or the batch was created outside the window", id, candidate)
	}
	if _, err = d.BeginBinding(ctx, d.contract, id, candidate, account); err != nil {
		return err
	}
	c, err := r.candidateCapture(ctx, d, client, id, candidate, account)
	if err != nil {
		return err
	}
	var results []string
	if status, reason := decodeSnapshot(c, candidate); reason == "" && status == "ended" {
		downloaded, resultErr := r.Client.BatchResults(ctx, candidate)
		if resultErr != nil {
			return safeError(resultErr)
		}
		results = make([]string, 0, len(downloaded))
		for _, v := range downloaded {
			results = append(results, v.CustomID)
		}
	}
	outcome, err := d.ApplyCandidateGet(ctx, d.contract, c, results, r.Now())
	if err != nil {
		return err
	}
	if outcome.Disposition == "bound" {
		s.Attached += len(u.group)
		return nil
	}
	s.Pending += len(u.group)
	for _, a := range u.group {
		s.recordPending(a)
	}
	return nil
}

func (r *Runner) chooseCandidate(ctx context.Context, d *Database, finder *batchFinder, u unresolved) (string, error) {
	id := u.catalog.SubmissionID
	sources := map[string]bool{}
	for _, batch := range []string{u.replay.CandidateJobID, u.catalog.BatchID} {
		if batch != "" {
			sources[batch] = true
		}
	}
	if u.found && u.replay.CreateCaptureID != "" {
		hint, err := createHint(ctx, d, id, u.replay.CreateCaptureID)
		if err != nil {
			return "", err
		}
		if hint != "" {
			sources[hint] = true
		}
	}
	if r.scan != nil && r.scan.Submissions[id] != nil {
		for _, h := range r.scan.Submissions[id].Historical {
			if h.Operation == "create" && h.ObservedBatch != "" {
				sources[h.ObservedBatch] = true
			}
		}
	}
	competing := fmt.Errorf("OCR batch submission %s has competing candidates; operator reconciliation required", id)
	if len(sources) > 1 {
		return "", competing
	}
	after, before := u.window()
	matches, err := finder.matches(ctx, u.catalog, after, before)
	if err != nil {
		return "", err
	}
	for source := range sources {
		for _, m := range matches {
			if m != source {
				return "", competing
			}
		}
		return source, nil
	}
	if len(matches) > 1 {
		return "", competing
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return "", nil
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
