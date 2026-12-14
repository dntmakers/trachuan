package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"reflect"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/sanitize"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type decision struct {
	outcome    string
	body       []byte
	redactions sanitize.Redactions
}

func decide(response transport.Response, fetchErr error, route ledger.Route) decision {
	status := response.Status
	switch {
	case status == 401 || status == 403 || status == 429:
		return decision{outcome: "denied"}
	case errors.Is(fetchErr, transport.ErrTooLarge):
		return decision{outcome: "invalid_body"}
	case status >= 300 && status <= 399:
		return decision{outcome: "redirect"}
	case status >= 500 && status <= 599:
		return decision{outcome: "failed"}
	case fetchErr != nil && !errors.Is(fetchErr, transport.ErrEncoding):
		return decision{outcome: "failed"}
	case status != 200 && status != 404 && status != 410:
		return decision{outcome: "unexpected_status"}
	case errors.Is(fetchErr, transport.ErrEncoding):
		return decision{outcome: "invalid_body"}
	}
	media, _, err := mime.ParseMediaType(response.Header["content-type"])
	if status == 200 && err != nil {
		return decision{outcome: "denied"}
	}
	if err != nil || (media != "text/html" && media != "application/xhtml+xml" && media != "text/plain") {
		return decision{outcome: "unsupported_media"}
	}
	if status == 200 && route != ledger.RouteFragment && media != "text/plain" && !bytes.Contains(response.Body, []byte("Singapore Statutes Online")) {
		return decision{outcome: "denied"}
	}
	body, redactions, err := sanitize.Page(response.Header["content-type"], response.Body)
	if err != nil {
		return decision{outcome: "invalid_body"}
	}
	outcome := "recorded"
	if status != 200 {
		outcome = "missing"
	}
	return decision{outcome: outcome, body: body, redactions: redactions}
}

func unexpectedGateError(err, transfer error) bool {
	if err == nil {
		return false
	}
	if transfer != nil && reflect.TypeOf(err).Comparable() && err == transfer {
		return false
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range many.Unwrap() {
			if unexpectedGateError(child, transfer) {
				return true
			}
		}
		return false
	}
	if single, ok := err.(interface{ Unwrap() error }); ok {
		return unexpectedGateError(single.Unwrap(), transfer)
	}
	if errors.Is(err, admission.ErrPaused) || errors.Is(err, admission.ErrWindowClosed) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	return true
}

func classify(ctx context.Context, cfg Config, line *manifestLine, response transport.Response, d decision, transferErr, runErr, gateErr error, retry int, links map[string]bool) (bool, string, error) {
	line.Outcome = d.outcome
	if unexpectedGateError(gateErr, transferErr) {
		return false, "", fmt.Errorf("gate: %w", gateErr)
	}
	switch d.outcome {
	case "denied":
		return false, "denied", nil
	case "redirect":
		return false, "redirect", nil
	case "invalid_body":
		return false, "invalid_body", nil
	}
	if errors.Is(runErr, admission.ErrWindowClosed) {
		line.Outcome = "interrupted"
		return false, "window_closed", nil
	}
	if errors.Is(runErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		line.Outcome = "interrupted"
		return false, "cancelled", nil
	}
	switch d.outcome {
	case "failed":
		if retry == 0 {
			return true, "", nil
		}
		return false, "failed", nil
	case "unsupported_media":
		return false, "", nil
	case "recorded", "missing":
		ref, err := cfg.Objects.Put(ctx, d.body)
		if err != nil {
			line.Outcome = "failed"
			return false, "", fmt.Errorf("store object: %w", err)
		}
		line.SHA256 = ref.SHA256
		line.Size = ref.Size
		line.Redactions = d.redactions
		collectLinks(links, line.URL, response.Header["content-type"], d.body)
		return false, "", nil
	default:
		return false, "unexpected_status", nil
	}
}
