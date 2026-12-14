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
	created bool
	err     error
	started time.Time
}

func (s *observingStore) Reserve(ctx context.Context, r ledger.Reservation) (bool, error) {
	s.started = r.StartedAt
	created, err := s.Store.Reserve(ctx, r)
	s.created = created
	s.err = err
	return created, err
}
func (s *observingStore) Finish(ctx context.Context, id string, c ledger.Completion) error {
	err := s.Store.Finish(ctx, id, c)
	s.err = err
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
		route, _ := transport.Route(u)
		for retry := progress.Attempts; retry <= 1; retry++ {
			resultLine, repeat, stop, err := runAttempt(ctx, cfg, number, u, route, retry, links)
			if resultLine {
				result.Attempts++
			}
			if err != nil {
				return result, err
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
			result.Recorded++
			break
		}
	}
	return result, nil
}

func runAttempt(ctx context.Context, cfg Config, number int, raw string, route ledger.Route, retry int, links map[string]bool) (bool, bool, string, error) {
	id := fmt.Sprintf("%s-f%02d-r%d", cfg.ID, number, retry)
	purpose := ledger.PurposeBody
	switch route {
	case ledger.RouteRobots, ledger.RouteTerms, ledger.RouteFAQ:
		purpose = ledger.PurposePolicy
	case ledger.RouteHome, ledger.RouteCatalogue:
		purpose = ledger.PurposeDiscovery
	}
	reservation := ledger.Reservation{ID: id, Scope: "fixture:" + cfg.ID, Session: cfg.Session, Route: route, Purpose: purpose, RetryOrdinal: int32(retry), MaxBytes: 2 * limit, MaxAttempts: 30, TotalBytes: 30 * 2 * limit}
	store := &observingStore{Store: cfg.Store}
	gate := &observingGate{Gate: cfg.Gate}
	var response transport.Response
	var transferErr error
	var choice decision
	runErr := attempt.Run(ctx, func(context.Context) error { return checkPermission(cfg) }, store, gate, reservation, func(ctx context.Context) (attempt.Observation, error) {
		var fetchErr error
		response, fetchErr = cfg.Fetcher.Fetch(ctx, transport.Request{URL: raw, MaxWireBytes: limit, MaxExpandedBytes: limit})
		choice = decide(response, fetchErr, route)
		if choice.outcome == "failed" {
			transferErr = fetchErr
		}
		challenge := choice.outcome == "denied" || choice.outcome == "invalid_body"
		return attempt.Observation{Sent: response.Sent, Status: response.Status, Challenge: challenge, RetryAfter: response.Header["retry-after"], WireBytes: response.WireBytes, ExpandedBytes: response.ExpandedBytes}, transferErr
	})
	if !store.created {
		switch {
		case errors.Is(runErr, errPermission):
			return false, false, "permission", nil
		case errors.Is(runErr, ledger.ErrBudget):
			return false, false, "budget", nil
		case errors.Is(runErr, attempt.ErrDuplicate):
			return false, false, "duplicate", nil
		case errors.Is(runErr, admission.ErrWindowClosed):
			return false, false, "window_closed", nil
		case errors.Is(runErr, context.Canceled):
			return false, false, "cancelled", nil
		default:
			return false, false, "", runErr
		}
	}
	started := store.started.UTC()
	elapsed := cfg.Now().Sub(started)
	if elapsed < 0 {
		elapsed = 0
	}
	line := manifestLine{Fixture: number, URL: raw, Attempt: id, Retry: retry, Route: route, StartedAt: started.Format(time.RFC3339), ElapsedMS: elapsed.Milliseconds(), Sent: response.Sent, Status: response.Status, Headers: safeHeaders(response.Header), WireBytes: response.WireBytes, ExpandedBytes: response.ExpandedBytes}
	if store.err != nil {
		line.Outcome = "failed"
		return true, false, "", errors.Join(fmt.Errorf("ledger: %w", runErr), writeManifest(cfg.Manifest, line))
	}
	if !response.Sent && response.Status != 0 {
		line.Status = 0
		line.Outcome = "failed"
		return true, false, "", errors.Join(errors.New("status without send"), writeManifest(cfg.Manifest, line))
	}
	repeat, stop, err := classify(ctx, cfg, &line, response, choice, transferErr, runErr, gate.err, retry, links)
	if err != nil {
		if line.Outcome == "" {
			line.Outcome = "failed"
		}
		return true, false, "", errors.Join(err, writeManifest(cfg.Manifest, line))
	}
	if err = writeManifest(cfg.Manifest, line); err != nil {
		return true, false, "", err
	}
	return true, repeat, stop, nil
}

func safeHeaders(in map[string]string) map[string]string {
	out := make(map[string]string)
	for _, k := range []string{"content-type", "content-length", "content-encoding", "etag", "last-modified", "cache-control", "expires", "date", "age", "vary", "retry-after", "location", "server", "via"} {
		if v, ok := in[k]; ok {
			if len(v) > 2048 {
				v = v[:2048]
			}
			out[k] = v
		}
	}
	return out
}
