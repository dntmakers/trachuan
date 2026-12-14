package fixture

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/attempt"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

const limit int64 = 20_000_000

type observingStore struct {
	attempt.Store
	created      bool
	err          error
	started      time.Time
	completion   *ledger.Completion
	beforeFinish func(*ledger.Completion)
}

func (s *observingStore) Reserve(ctx context.Context, r ledger.Reservation) (bool, error) {
	s.started = r.StartedAt
	created, err := s.Store.Reserve(ctx, r)
	s.created = created
	s.err = err
	return created, err
}
func (s *observingStore) Finish(ctx context.Context, id string, c ledger.Completion) error {
	if s.beforeFinish != nil {
		s.beforeFinish(&c)
	}
	err := s.Store.Finish(ctx, id, c)
	s.err = err
	if err == nil {
		s.completion = &c
	}
	return err
}

type observingGate struct {
	attempt.Gate
	err error
}

func (g *observingGate) Do(ctx context.Context, p func(context.Context) error, r func(context.Context, time.Time) error, f func(context.Context) (admission.Outcome, error)) error {
	g.err = g.Gate.Do(ctx, p, r, f)
	return g.err
}

func Capture(ctx context.Context, cfg Config) (Result, error) {
	var result Result
	if !regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`).MatchString(cfg.ID) || len(cfg.ID) > 32 || len(cfg.Extra) > 7 || cfg.Now == nil || cfg.Gate == nil || cfg.Store == nil || cfg.Fetcher == nil || cfg.Objects == nil || cfg.Manifest == nil || cfg.Session == "" {
		return result, errors.New("invalid capture configuration")
	}
	if !cfg.Resume && len(cfg.Recorded) > 0 {
		return result, errors.New("resume required")
	}
	if err := validateCandidateExtras(cfg.Extra); err != nil {
		return result, err
	}
	urls := append(Candidates(), cfg.Extra...)
	for _, u := range urls {
		if _, err := transport.Route(u); err != nil {
			return result, fmt.Errorf("invalid candidate: %w", err)
		}
	}
	links := make(map[string]bool)
	if err := recordedLinks(ctx, cfg, links); err != nil {
		return result, err
	}
	for i, u := range urls {
		number := i + 1
		progress := cfg.Recorded[number]
		if progress.Attempts < 0 || progress.Attempts > 2 {
			return result, errors.New("invalid fixture progress")
		}
		if progress.Done {
			continue
		}
		if progress.Attempts == 2 {
			result.Skipped++
			continue
		}
		if number > 23 && !links[u] {
			return result, errors.New("extra URL not found in recorded pages")
		}
		if binding, ok := cfg.Manifest.(*CaptureBinding); ok && number > len(Candidates()) && number-len(Candidates()) > len(binding.BoundExtras()) {
			if err := binding.Extend(cfg.Extra[:number-len(Candidates())], links); err != nil {
				return result, errors.Join(fmt.Errorf("extend capture binding: %w", err), cfg.Gate.Pause())
			}
		}
		route, _ := transport.Route(u)
		for retry := progress.Attempts; retry <= 1; retry++ {
			resultLine, repeat, stop, err := runAttempt(ctx, cfg, number, u, route, retry, links)
			if resultLine != noAttempt {
				result.Attempts++
			}
			if err != nil {
				result.Stopped = stop
				return result, err
			}
			if stop == "duplicate" {
				if _, bound := cfg.Manifest.(*CaptureBinding); bound {
					return result, errors.Join(ErrManifestIncomplete, cfg.Gate.Pause())
				}
			}
			if stop == "duplicate" && cfg.Resume {
				if retry == 0 {
					continue
				}
				result.Skipped++
				break
			}
			if stop != "" {
				result.Stopped = stop
				return result, nil
			}
			if repeat {
				continue
			}
			if resultLine == retainedAttempt {
				result.Recorded++
			}
			break
		}
	}
	return result, nil
}

type attemptState uint8

const (
	noAttempt attemptState = iota
	completedAttempt
	retainedAttempt
)

func decideCaptureResponse(response transport.Response, fetchErr error, route ledger.Route) decision {
	if !response.PartialHeaders {
		return decide(response, fetchErr, route)
	}
	partial := response
	partial.Header = response.RejectedHeaders
	choice := decide(partial, fetchErr, route)
	values, _ := headerValues(response.RejectedHeaders, "Content-Type")
	if response.Status != 200 || len(values) != 0 || hasWAF(response) {
		return choice
	}
	switch {
	case response.Overrun || errors.Is(fetchErr, transport.ErrTooLarge):
		return decision{outcome: "invalid_body"}
	case attempt.IsSafetyRefusal(fetchErr):
		return decision{outcome: "refused"}
	default:
		return decision{outcome: "failed"}
	}
}

func runAttempt(ctx context.Context, cfg Config, number int, raw string, route ledger.Route, retry int, links map[string]bool) (attemptState, bool, string, error) {
	id := fmt.Sprintf("%s-f%02d-r%d", cfg.ID, number, retry)
	purpose := recorderPurpose(route)
	if purpose == "" {
		return noAttempt, false, "", errors.New("invalid recorder route")
	}
	reservation := ledger.Reservation{ID: id, Scope: "fixture:" + cfg.ID, Session: cfg.Session, Route: route, Purpose: purpose, RetryOrdinal: int32(retry), MaxBytes: 2 * limit, MaxAttempts: 30, TotalBytes: 30 * 2 * limit}
	store := &observingStore{Store: cfg.Store}
	gate := &observingGate{Gate: cfg.Gate}
	var response transport.Response
	var transferErr error
	var choice decision
	var prepareErr, policyPauseErr error
	policyFailed, fetched, policyPauseAttempted := false, false, false
	updatePolicy := func(status int, stored, safetyStop, alreadyPaused bool) {
		_, contentType, _ := responseMedia(response.Header)
		policyFailed = !policySuccess(route, choice.outcome, status, contentType, stored, safetyStop)
		if policyFailed && !alreadyPaused && !policyPauseAttempted {
			policyPauseErr = cfg.Gate.Pause()
			policyPauseAttempted = true
		}
	}
	if isPolicyRoute(route) {
		store.beforeFinish = func(completion *ledger.Completion) {
			status := 0
			if completion.Status != nil {
				status = int(*completion.Status)
			}
			updatePolicy(status, choice.ref.SHA256 != "", completion.Paused || completion.Overrun, completion.Paused)
			if policyFailed {
				completion.Paused = true
			}
		}
	}
	policyFinish := store.beforeFinish
	var frozen frozenCapture
	store.beforeFinish = func(completion *ledger.Completion) {
		if policyFinish != nil {
			policyFinish(completion)
		}
		frozen = freezeCapture(captureFacts{number: number, retry: retry, id: id, raw: raw, route: route, started: store.started, response: response, completion: completion, choice: choice, transferErr: transferErr, gateErr: gate.err, prepareErr: prepareErr, policyPauseErr: policyPauseErr, callerCause: context.Cause(ctx), fetched: fetched, policyFailed: policyFailed, links: links})
	}
	runErr := attempt.RunWithPrepare(ctx, func(context.Context) error { return checkPermission(cfg) }, store, gate, reservation, func(ctx context.Context) (attempt.Observation, error) {
		var fetchErr error
		fetched = true
		response, fetchErr = cfg.Fetcher.Fetch(ctx, transport.Request{URL: raw, MaxWireBytes: limit, MaxExpandedBytes: limit})
		choice = decideCaptureResponse(response, fetchErr, route)
		discardDecode := choice.outcome == "unsupported_media" && (errors.Is(fetchErr, transport.ErrDecode) || errors.Is(fetchErr, transport.ErrEncoding)) && !errors.Is(fetchErr, context.Canceled) && !errors.Is(fetchErr, context.DeadlineExceeded)
		if discardDecode {
			transferErr = nil
		} else {
			transferErr = fetchErr
		}
		challenge := choice.outcome == "denied"
		return attempt.Observation{Sent: response.Sent, Status: response.Status, Challenge: challenge, Overrun: response.Overrun, InvalidBody: choice.outcome == "invalid_body", RetryAfter: response.RetryAfter, WireBytes: response.WireBytes, ExpandedBytes: response.ExpandedBytes}, transferErr
	}, func(prepareCtx context.Context) error {
		if isPolicyRoute(route) && len(response.RetryAfter) == 0 {
			updatePolicy(response.Status, true, false, false)
		}
		if choice.outcome == "recorded" || choice.outcome == "missing" {
			choice.ref, prepareErr = cfg.Objects.Put(prepareCtx, choice.body)
		}
		return prepareErr
	})
	if !store.created {
		switch {
		case errors.Is(runErr, errPermission):
			return noAttempt, false, "permission", nil
		case errors.Is(runErr, ledger.ErrBudget):
			return noAttempt, false, "budget", nil
		case errors.Is(runErr, attempt.ErrDuplicate):
			return noAttempt, false, "duplicate", nil
		case errors.Is(runErr, admission.ErrWindowClosed):
			return noAttempt, false, "window_closed", nil
		case errors.Is(runErr, context.Canceled):
			return noAttempt, false, "cancelled", nil
		default:
			return noAttempt, false, "", runErr
		}
	}
	if store.err != nil || store.completion == nil || !frozen.ready {
		stop := frozen.stop
		if !frozen.ready {
			_, stop, _ = stopDecision(ctx, choice, transferErr, gate.err)
		}
		stop = invocationStop(ctx, gate.err, transferErr, stop, frozen.line.Outcome)
		if errors.Is(transferErr, admission.ErrPermissionRevoked) {
			stop = "permission"
		}
		return completedAttempt, false, stop, errors.Join(errors.New("ledger completion unavailable"), store.err, runErr, policyPauseErr, cfg.Gate.Pause())
	}
	stop := invocationStop(ctx, gate.err, transferErr, frozen.stop, frozen.line.Outcome)
	if frozen.err != nil {
		return completedAttempt, false, stop, errors.Join(frozen.err, runErr, writeCaptureManifest(cfg, frozen.line))
	}
	if err := writeCaptureManifest(cfg, frozen.line); err != nil {
		return completedAttempt, false, stop, err
	}
	if frozen.line.Outcome == "recorded" || frozen.line.Outcome == "missing" {
		return retainedAttempt, frozen.repeat, stop, nil
	}
	return completedAttempt, frozen.repeat, stop, nil
}
