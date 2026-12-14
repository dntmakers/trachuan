package fixture

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/attempt"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type captureFacts struct {
	number, retry                                    int
	id, raw                                          string
	route                                            ledger.Route
	started                                          time.Time
	response                                         transport.Response
	completion                                       *ledger.Completion
	choice                                           decision
	transferErr, gateErr, prepareErr, policyPauseErr error
	callerCause                                      error
	fetched, policyFailed                            bool
	links                                            map[string]bool
}

type frozenCapture struct {
	line   manifestLine
	repeat bool
	stop   string
	err    error
	ready  bool
}

func freezeCapture(f captureFacts) frozenCapture {
	status := 0
	if f.completion.Status != nil {
		status = int(*f.completion.Status)
	}
	evidence := makeResponseEvidence(f.response.Header, f.response.InterimHeaders, f.response.RejectedHeaders)
	deadline, valid, invalid := admission.EvaluateRetryAfter(f.response.RetryAfter)
	if _, present := evidence.Headers["retry-after"]; present && (!valid || invalid != nil) {
		delete(evidence.Headers, "retry-after")
		evidence.Incomplete = true
	}
	line := manifestLine{Fixture: f.number, URL: f.raw, Attempt: f.id, Retry: f.retry, Route: f.route, StartedAt: f.started.UTC().Format(time.RFC3339Nano), ElapsedMS: f.completion.Elapsed.Milliseconds(), Sent: f.completion.Sent, Status: status, Headers: evidence.Headers, WAFActions: evidence.WAFActions, EvidenceIncomplete: evidence.Incomplete, LocationLengths: evidence.LocationLengths, WireBytes: f.completion.WireBytes, ExpandedBytes: f.completion.ExpandedBytes, Overrun: f.completion.Overrun}
	line.PauseReasons = make([]string, 0)
	if f.completion.Paused {
		if f.choice.outcome == "denied" {
			line.PauseReasons = append(line.PauseReasons, "denied")
		}
		if f.choice.outcome == "invalid_body" || f.completion.Overrun {
			line.PauseReasons = append(line.PauseReasons, "invalid_body")
		}
		if f.policyFailed {
			line.PauseReasons = append(line.PauseReasons, "policy")
		}
		if f.choice.outcome == "refused" || attempt.IsSafetyRefusal(f.transferErr) {
			line.PauseReasons = append(line.PauseReasons, "refused")
		}
		if valid {
			line.PauseReasons = append(line.PauseReasons, "retry_after")
			line.RetryAfterUntil = deadline.UTC().Format("2006-01-02T15:04:05.000000000Z")
		}
		if invalid != nil {
			line.PauseReasons = append(line.PauseReasons, "retry_after_review")
		}
		if f.prepareErr != nil {
			line.PauseReasons = append(line.PauseReasons, "storage")
		}
		if len(line.PauseReasons) == 0 {
			line.PauseReasons = append(line.PauseReasons, "shared")
		}
		sort.Strings(line.PauseReasons)
	}
	frozen := frozenCapture{line: line, ready: true}
	if f.prepareErr != nil {
		frozen.line.Outcome = "failed"
		if f.policyFailed {
			frozen.stop = "failed"
		}
		frozen.err = errors.Join(fmt.Errorf("store object: %w", f.prepareErr), f.policyPauseErr)
		return frozen
	}
	if !f.response.Sent && f.response.Status != 0 {
		frozen.line.Outcome = "failed"
		frozen.err = errors.New("status without send")
		return frozen
	}
	gateErr := f.gateErr
	if f.fetched {
		if attempt.IOInterrupted(f.transferErr) {
			gateErr = f.transferErr
		} else {
			gateErr = nil
		}
	}
	frozen.repeat, frozen.stop, frozen.err = classify(context.Background(), &frozen.line, f.response, f.choice, f.transferErr, gateErr, f.retry, f.links)
	if frozen.line.Outcome == "recorded" || frozen.line.Outcome == "missing" {
		frozen.line.MediaType, _, _ = responseMedia(f.response.Header)
	}
	if f.fetched && unexpectedGateError(f.gateErr, f.transferErr, f.callerCause) {
		frozen.err = errors.Join(frozen.err, fmt.Errorf("gate: %w", f.gateErr))
	}
	if f.policyFailed {
		frozen.repeat = false
		if frozen.stop == "" {
			frozen.stop = frozen.line.Outcome
		}
	}
	if errors.Is(f.transferErr, admission.ErrPermissionRevoked) {
		frozen.stop = "permission"
	}
	frozen.err = errors.Join(frozen.err, f.policyPauseErr)
	return frozen
}

func invocationStop(ctx context.Context, gateErr, transferErr error, current string, outcome string) string {
	if outcome == "denied" || outcome == "invalid_body" || outcome == "refused" {
		return current
	}
	if errors.Is(transferErr, admission.ErrPermissionRevoked) {
		return "permission"
	}
	if ctx.Err() != nil {
		return "cancelled"
	}
	if errors.Is(gateErr, admission.ErrWindowClosed) {
		return "window_closed"
	}
	if errors.Is(gateErr, admission.ErrPaused) {
		return "paused"
	}
	if errors.Is(gateErr, context.Canceled) || (errors.Is(gateErr, context.DeadlineExceeded) && !errors.Is(gateErr, admission.ErrAttemptTimeout)) {
		return "cancelled"
	}
	return current
}
