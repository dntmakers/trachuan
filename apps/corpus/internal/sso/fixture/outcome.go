package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"reflect"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/attempt"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/sanitize"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type decision struct {
	outcome    string
	body       []byte
	redactions sanitize.Redactions
	ref        sgcache.Ref
}

func headerValues(h http.Header, name string) ([]string, bool) {
	var values []string
	present := false
	for key, v := range h {
		if strings.EqualFold(key, name) {
			present = true
			values = append(values, v...)
		}
	}
	return values, present
}

func responseMedia(h http.Header) (string, string, bool) {
	values, _ := headerValues(h, "Content-Type")
	if len(values) != 1 {
		return "", "", false
	}
	base, _, _ := strings.Cut(values[0], ";")
	media, _, err := mime.ParseMediaType(strings.TrimSpace(base))
	major, minor, hasSlash := strings.Cut(media, "/")
	if err != nil || !hasSlash || major == "" || minor == "" {
		return "", values[0], false
	}
	return media, values[0], true
}

func hasWAF(response transport.Response) bool {
	for _, h := range response.InterimHeaders {
		if _, present := headerValues(h, "X-Amzn-Waf-Action"); present {
			return true
		}
	}
	if _, present := headerValues(response.RejectedHeaders, "X-Amzn-Waf-Action"); present {
		return true
	}
	_, present := headerValues(response.Header, "X-Amzn-Waf-Action")
	return present
}

func decide(response transport.Response, fetchErr error, route ledger.Route) decision {
	status := response.Status
	if hasWAF(response) || status == 401 || status == 403 || status == 429 {
		return decision{outcome: "denied"}
	}
	var media, contentType string
	var validMedia bool
	if status == 200 || status == 404 || status == 410 {
		media, contentType, validMedia = responseMedia(response.Header)
	}
	switch {
	case status == 200 && !validMedia:
		return decision{outcome: "denied"}
	case response.Overrun || errors.Is(fetchErr, transport.ErrTooLarge):
		return decision{outcome: "invalid_body"}
	case attempt.IsSafetyRefusal(fetchErr):
		return decision{outcome: "refused"}
	case status >= 300 && status <= 399:
		return decision{outcome: "redirect"}
	case status >= 500 && status <= 599:
		return decision{outcome: "failed"}
	case status == 0 && fetchErr != nil:
		return decision{outcome: "failed"}
	case status != 200 && status != 404 && status != 410:
		return decision{outcome: "unexpected_status"}
	case fetchErr != nil && !errors.Is(fetchErr, transport.ErrEncoding) && !errors.Is(fetchErr, transport.ErrDecode):
		return decision{outcome: "failed"}
	case !validMedia || (media != "text/html" && media != "text/plain"):
		return decision{outcome: "unsupported_media"}
	case errors.Is(fetchErr, transport.ErrEncoding) || errors.Is(fetchErr, transport.ErrDecode):
		return decision{outcome: "invalid_body"}
	}
	body, redactions, err := sanitize.Page(contentType, response.Body)
	if errors.Is(err, sanitize.ErrEncoding) {
		return decision{outcome: "invalid_body"}
	}
	if status == 200 && route != ledger.RouteFragment && media == "text/html" && !bytes.Contains(response.Body, []byte("Singapore Statutes Online")) {
		return decision{outcome: "denied"}
	}
	if err != nil {
		return decision{outcome: "invalid_body"}
	}
	if status == 200 && route != ledger.RouteFragment && media == "text/html" && !bytes.Contains(body, []byte("Singapore Statutes Online")) {
		return decision{outcome: "invalid_body"}
	}
	if status == 200 && (route == ledger.RouteTerms || route == ledger.RouteFAQ) && media == "text/plain" {
		return decision{outcome: "unsupported_media"}
	}
	outcome := "recorded"
	if status != 200 {
		outcome = "missing"
	}
	return decision{outcome: outcome, body: body, redactions: redactions}
}

func unexpectedGateError(err, transfer error, ignored ...error) bool {
	if err == nil {
		return false
	}
	for _, cause := range ignored {
		if cause != nil && errors.Is(cause, err) {
			return false
		}
	}
	if transfer != nil && reflect.TypeOf(err).Comparable() && err == transfer {
		return false
	}
	if many, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range many.Unwrap() {
			if unexpectedGateError(child, transfer, ignored...) {
				return true
			}
		}
		return false
	}
	if single, ok := err.(interface{ Unwrap() error }); ok {
		return unexpectedGateError(single.Unwrap(), transfer, ignored...)
	}
	if errors.Is(transfer, err) {
		return false
	}
	if errors.Is(err, admission.ErrPaused) || errors.Is(err, admission.ErrWindowClosed) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	return true
}

func stopDecision(ctx context.Context, d decision, transferErr, gateErr error) (string, string, bool) {
	switch d.outcome {
	case "denied", "invalid_body", "refused":
		return d.outcome, d.outcome, true
	}
	if ctx.Err() != nil || ((errors.Is(gateErr, context.Canceled) || errors.Is(gateErr, context.DeadlineExceeded) && !errors.Is(gateErr, admission.ErrAttemptTimeout)) && !errors.Is(gateErr, admission.ErrPaused) && !errors.Is(gateErr, admission.ErrWindowClosed)) {
		return "interrupted", "cancelled", true
	}
	if errors.Is(gateErr, admission.ErrWindowClosed) {
		return "interrupted", "window_closed", true
	}
	if errors.Is(gateErr, admission.ErrPaused) {
		return "interrupted", "paused", true
	}
	return "", "", false
}

func classify(ctx context.Context, line *manifestLine, response transport.Response, d decision, transferErr, gateErr error, retry int, links map[string]bool) (bool, string, error) {
	line.Outcome = d.outcome
	var independent error
	if unexpectedGateError(gateErr, transferErr) {
		independent = fmt.Errorf("gate: %w", gateErr)
	}
	if outcome, stop, ok := stopDecision(ctx, d, transferErr, gateErr); ok {
		line.Outcome = outcome
		return false, stop, independent
	}
	if independent != nil {
		return false, "", independent
	}
	switch d.outcome {
	case "redirect":
		return false, "redirect", nil
	case "failed":
		if retry == 0 {
			return true, "", nil
		}
		return false, "failed", nil
	case "unsupported_media":
		return false, "", nil
	case "recorded", "missing":
		line.SHA256 = d.ref.SHA256
		line.Size = d.ref.Size
		line.Redactions = d.redactions
		if d.outcome == "recorded" && line.Status == 200 && line.Route != ledger.RouteFragment {
			collectLinks(links, line.URL, response.Header.Get("Content-Type"), d.body)
		}
		return false, "", nil
	default:
		return false, "unexpected_status", nil
	}
}
