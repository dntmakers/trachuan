package fixture

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"sort"
	"strings"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
)

func validateOrdinaryEvidence(fields map[string]json.RawMessage) error {
	required := map[string]bool{}
	for _, key := range []string{"fixture", "url", "attempt", "retry", "route", "started_at", "elapsed_ms", "sent", "status", "headers", "waf_actions", "pause_reasons", "wire_bytes", "expanded_bytes", "overrun", "sha256", "size", "redactions", "outcome"} {
		required[key] = true
	}
	optional := map[string]bool{"media_type": true, "retry_after_until": true, "evidence_incomplete": true, "location_lengths": true}
	for key, value := range fields {
		if (!required[key] && !optional[key]) || bytes.Equal(value, []byte("null")) {
			return errors.New("invalid ordinary field")
		}
		delete(required, key)
	}
	if len(required) != 0 {
		return errors.New("incomplete ordinary line")
	}
	var line manifestLine
	raw, err := json.Marshal(fields)
	if err != nil || json.Unmarshal(raw, &line) != nil || line.Headers == nil || line.PauseReasons == nil || !validWAFActions(fields["waf_actions"]) {
		return errors.New("invalid ordinary evidence")
	}
	if len(line.WAFActions) > 0 && line.Outcome != "denied" {
		return errors.New("WAF action outcome mismatch")
	}
	allowed := map[string]bool{"denied": true, "invalid_body": true, "policy": true, "refused": true, "retry_after": true, "retry_after_review": true, "shared": true, "storage": true}
	if !sort.StringsAreSorted(line.PauseReasons) {
		return errors.New("unsorted pause reasons")
	}
	for i, reason := range line.PauseReasons {
		if !allowed[reason] || i > 0 && reason == line.PauseReasons[i-1] {
			return errors.New("invalid pause reasons")
		}
		switch reason {
		case "denied":
			if line.Outcome != "denied" {
				return errors.New("denial cause mismatch")
			}
		case "invalid_body":
			if line.Outcome != "invalid_body" && (line.Outcome != "denied" || !line.Overrun) {
				return errors.New("invalid body cause mismatch")
			}
		case "refused":
			if line.Outcome != "refused" && line.Outcome != "denied" && (line.Outcome != "invalid_body" || !line.Overrun) {
				return errors.New("refusal cause mismatch")
			}
		case "storage":
			if line.Outcome != "failed" || !line.Sent || (line.Status != 200 && line.Status != 404 && line.Status != 410) {
				return errors.New("storage cause mismatch")
			}
		case "policy":
			if !isPolicyRoute(line.Route) {
				return errors.New("policy cause mismatch")
			}
		}
	}
	for _, reason := range []string{"denied", "invalid_body", "refused"} {
		i := sort.SearchStrings(line.PauseReasons, reason)
		if line.Outcome == reason && (i == len(line.PauseReasons) || line.PauseReasons[i] != reason) {
			return errors.New("missing outcome pause cause")
		}
	}
	hasRetry := sort.SearchStrings(line.PauseReasons, "retry_after") < len(line.PauseReasons) && line.PauseReasons[sort.SearchStrings(line.PauseReasons, "retry_after")] == "retry_after"
	if locationLengths, ok := fields["location_lengths"]; ok {
		var lengths []json.RawMessage
		if json.Unmarshal(locationLengths, &lengths) != nil || lengths == nil {
			return errors.New("invalid location lengths")
		}
		for _, length := range lengths {
			if bytes.Equal(length, []byte("null")) {
				return errors.New("null location length")
			}
		}
	}
	if headerErr := validateOrdinaryHeaders(fields["headers"], line, hasRetry); headerErr != nil {
		return headerErr
	}
	redactions, err := uniqueFields(fields["redactions"])
	if err != nil || len(redactions) != 4 {
		return errors.New("invalid redactions")
	}
	for _, key := range []string{"hidden_inputs", "meta_tokens", "nonces", "scripts"} {
		var count int
		if len(redactions[key]) == 0 || bytes.Equal(redactions[key], []byte("null")) || json.Unmarshal(redactions[key], &count) != nil || count < 0 {
			return errors.New("invalid redactions")
		}
	}
	_, hasDeadline := fields["retry_after_until"]
	if hasRetry != hasDeadline {
		return errors.New("retry deadline mismatch")
	}
	if hasDeadline {
		parsed, parseErr := time.Parse("2006-01-02T15:04:05.000000000Z", line.RetryAfterUntil)
		if parseErr != nil || parsed.UTC().Format("2006-01-02T15:04:05.000000000Z") != line.RetryAfterUntil {
			return errors.New("invalid retry deadline")
		}
		if final, finalErr := http.ParseTime(line.Headers["retry-after"]); finalErr == nil && final.After(parsed) {
			return errors.New("retry deadline precedes final header")
		}
	}
	retained := line.Outcome == "recorded" || line.Outcome == "missing"
	if line.ElapsedMS < 0 || line.WireBytes < 0 || line.ExpandedBytes < 0 || line.Size < 0 || line.Status != 0 && (!line.Sent || line.Status < 200 || line.Status > 599) {
		return errors.New("invalid transfer facts")
	}
	if !ordinaryOutcomeConsistent(line) {
		return errors.New("manifest status outcome mismatch")
	}
	if retained {
		decoded, decodeErr := hex.DecodeString(line.SHA256)
		if decodeErr != nil || len(decoded) != 32 || strings.ToLower(line.SHA256) != line.SHA256 {
			return errors.New("invalid object reference")
		}
	} else if line.SHA256 != "" || line.Size != 0 {
		return errors.New("unexpected object reference")
	}
	_, hasMedia := fields["media_type"]
	if retained != hasMedia || hasMedia && line.MediaType != "text/html" && line.MediaType != "text/plain" {
		return errors.New("invalid retained media")
	}
	if retained {
		if contentType, ok := line.Headers["content-type"]; ok {
			media, _, parseErr := mime.ParseMediaType(contentType)
			if parseErr != nil || media != line.MediaType {
				return errors.New("content type mismatch")
			}
		} else if !line.EvidenceIncomplete {
			return errors.New("missing content type evidence")
		}
	}
	return nil
}

func ordinaryOutcomeConsistent(line manifestLine) bool {
	completion := ledger.Completion{Sent: line.Sent, Paused: len(line.PauseReasons) != 0, Overrun: line.Overrun}
	if line.Status != 0 {
		status := int32(line.Status)
		completion.Status = &status
	}
	switch line.Outcome {
	case "recorded":
		completion.Outcome = ledger.OutcomeSuccess
	case "missing", "redirect", "unexpected_status", "invalid_body":
		completion.Outcome = ledger.OutcomeFailure
	case "unsupported_media":
		completion.Outcome = ledger.OutcomeFailure
		if line.Status == 200 {
			completion.Outcome = ledger.OutcomeSuccess
		}
	case "denied":
		completion.Outcome = ledger.OutcomeDenied
	case "failed", "refused":
		completion.Outcome = ledger.OutcomeRefused
		if line.Sent {
			completion.Outcome = ledger.OutcomeFailure
		}
	case "interrupted":
		completion.Outcome = ledger.OutcomeRefused
		if line.Sent {
			completion.Outcome = ledger.OutcomeInterrupted
		}
	default:
		return false
	}
	return matchingOutcome(line.Outcome, &completion)
}

func validateOrdinaryHeaders(raw json.RawMessage, line manifestLine, hasRetry bool) error {
	headers, err := uniqueFields(raw)
	if err != nil {
		return errors.New("invalid headers")
	}
	allowed := map[string]bool{"content-type": true, "content-length": true, "content-encoding": true, "etag": true, "last-modified": true, "cache-control": true, "expires": true, "date": true, "age": true, "vary": true, "retry-after": true, "location": true}
	for name, value := range headers {
		var text string
		if !allowed[name] || bytes.Equal(value, []byte("null")) || json.Unmarshal(value, &text) != nil || len(text) > 2048 || strings.Trim(text, " \t") != text {
			return errors.New("invalid header evidence")
		}
		if name == "location" {
			if text == "redacted" {
				if !line.EvidenceIncomplete || len(line.LocationLengths) == 0 {
					return errors.New("invalid redacted location")
				}
			} else if !allowedLocation(text) {
				return errors.New("invalid location")
			}
		} else if !validEvidenceValue(name, text) {
			return errors.New("invalid header value")
		}
		if name == "retry-after" && !hasRetry {
			return errors.New("retry header without cause")
		}
	}
	if len(line.LocationLengths) > 0 && line.Headers["location"] != "redacted" {
		return errors.New("unexpected location lengths")
	}
	for _, length := range line.LocationLengths {
		if length < 0 {
			return errors.New("invalid location length")
		}
	}
	return nil
}
