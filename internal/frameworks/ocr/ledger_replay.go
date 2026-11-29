package ocr

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

const claudeReservation = int64(4_640_000)

type ledgerAttempt struct {
	breach              int64
	state               attemptState
	record              ledgerRecord
	finished, abandoned bool
	uncertain           bool
	cost                int64
	reading             string
	evidence            string
	pageEvidence        string
	failure             string
	usage               *OpenAIUsage
	cancelled           bool
	superseded          bool
}

type pageIdentity struct {
	Bundle          string
	Page            int
	Image           string
	CheckKey        string
	InputDigest     string
	PreflightID     string
	MaxVision       int
	Reserved        int64
	RetryAllowed    bool
	OpenAIDebit     ledgerRecord
	OpenAIKey       checkerKey
	OpenAIVisionKey string
}

func hashLine(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func validHex(value string, length int) bool {
	data, err := hex.DecodeString(value)
	return err == nil && len(value) == length && hex.EncodeToString(data) == value
}
func utcTime(value string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || t.UTC().Format(time.RFC3339Nano) != value {
		return time.Time{}, errors.New("invalid ledger time")
	}
	return t, nil
}

func replayLedger(records []ledgerRecord) (map[string]ledgerAttempt, error) {
	attempts := map[string]ledgerAttempt{}
	disabledRecipes := map[string]bool{}
	sends := &sendReplay{sendIDs: map[string]bool{}, sendRecords: map[string]ledgerRecord{}, approved: map[string]bool{}, approvalAt: map[string]time.Time{}, closed: map[string]bool{}, paidSends: map[string]bool{}, paidSendIDs: map[string]string{}, oauthRuns: map[string]bool{}, preflights: map[string]ledgerRecord{}, preflightOK: map[string]bool{}, preflightAt: map[string]time.Time{}, consumed: map[string]bool{}}
	sendIDs, paidSends, oauthRuns := sends.sendIDs, sends.paidSends, sends.oauthRuns
	for i, record := range records {
		if i == 0 {
			continue
		}
		if record.Reason != "" && record.Kind != "input_bound_breach" {
			return nil, errors.New("unexpected breach reason")
		}
		if record.Usage != nil && record.Kind != "complete" {
			return nil, errors.New("unexpected OpenAI usage")
		}
		if !validHex(record.RunID, 32) {
			return nil, errors.New("invalid OCR run ID")
		}
		switch record.Kind {
		case "vision", "claude", "openai":
			if !validHex(record.ID, 32) || !validHex(record.PDF, 64) || !validHex(record.TermsDigest, 64) || record.Code == "" || record.Version == "" || record.TermsID == "" || record.LedgerID != "" || record.Protocol != "" || record.Cost != 0 || record.Input != 0 || record.Output != 0 || record.Account != "" || record.Operation != "" || record.Parent != "" {
				return nil, errors.New("invalid OCR attempt")
			}
			if _, err := utcTime(record.At); err != nil {
				return nil, err
			}
			if _, ok := attempts[record.ID]; ok || sendIDs[record.ID] {
				return nil, errors.New("duplicate OCR attempt")
			}
			if record.Reading != "" || record.Evidence != "" || record.Failure != "" {
				return nil, errors.New("invalid OCR attempt")
			}
			if record.Kind == "vision" && (!validHex(record.Bundle, 64) || record.Page <= 0 || !validHex(record.Image, 64) || record.CheckKey != "" || record.InputDigest != "") {
				return nil, errors.New("invalid Vision page identity")
			}
			if (record.Kind == "claude" || record.Kind == "openai") && (record.Bundle != "" || record.Page != 0 || record.Image != "" || !validHex(record.CheckKey, 64) || !validHex(record.InputDigest, 64)) {
				return nil, errors.New("invalid checker attempt")
			}
			if (record.Kind == "vision" && (record.Reserved != 0 || record.Units != 1)) || (record.Kind == "claude" && (record.Reserved != claudeReservation || record.Units != 0)) {
				return nil, errors.New("invalid OCR reservation")
			}
			if record.Kind == "openai" {
				if disabledRecipes[record.RecipeSHA256] {
					return nil, errors.New("disabled OpenAI recipe")
				}
				if err := validateOpenAIReplayDebit(record); err != nil {
					return nil, err
				}
			} else if record.RecipeSHA256 != "" || record.ActivationSHA256 != "" || record.ImageCount != 0 || record.VisionTextBytes != 0 || record.AdmittedInputTokens != 0 || record.CreateBodySHA256 != "" {
				return nil, errors.New("unexpected OpenAI debit binding")
			}
			for _, prior := range attempts {
				if record.Kind == "vision" && prior.record.Kind == "vision" && prior.record.Bundle == record.Bundle && prior.record.Page == record.Page {
					if prior.record.Code != record.Code || prior.record.Version != record.Version || prior.record.PDF != record.PDF || prior.record.Image != record.Image || prior.record.TermsID != record.TermsID || prior.record.TermsDigest != record.TermsDigest || (!prior.superseded && (prior.state == stateInFlight || prior.state == stateUncertain || prior.state == stateSucceeded)) {
						return nil, errors.New("duplicate or mismatched Vision page attempt")
					}
				}
				if (record.Kind == "claude" || record.Kind == "openai") && prior.record.Kind == record.Kind && prior.record.Code == record.Code && prior.record.Version == record.Version && prior.record.PDF == record.PDF && prior.record.CheckKey == record.CheckKey && (!prior.superseded && (prior.state == stateInFlight || prior.state == stateUncertain || prior.state == stateSucceeded)) {
					return nil, errors.New("duplicate checker attempt")
				}
			}
			if record.Kind == "vision" && !oauthRuns[record.RunID] {
				return nil, errors.New("missing OAuth preparation")
			}
			if record.Kind == "claude" || record.Kind == "openai" {
				if err := sends.consumePreflight(record); err != nil {
					return nil, err
				}
			} else if record.PreflightID != "" {
				return nil, errors.New("invalid Vision preflight")
			}
			attempt := ledgerAttempt{record: record, cost: record.Reserved}
			if err := attempt.advance(record.Kind); err != nil {
				return nil, err
			}
			attempts[record.ID] = attempt
		case "send", "body_approved", "preflight_ok":
			if err := sends.apply(record, attempts); err != nil {
				return nil, err
			}
		case "input_bound_breach":
			if err := applyInputBreach(record, attempts, sends); err != nil {
				return nil, err
			}
			disabledRecipes[attempts[record.ID].record.RecipeSHA256] = true
		case "page_evidence":
			previous, ok := attempts[record.ID]
			if !ok || previous.record.Kind != "vision" || previous.finished || previous.abandoned || previous.pageEvidence != "" || !paidSends[record.ID] || !sends.approved[sends.paidSendIDs[record.ID]] || !validHex(record.Reading, 64) {
				return nil, errors.New("invalid Vision evidence anchor")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started) {
				return nil, errors.New("invalid Vision evidence time")
			}
			if record != (ledgerRecord{Kind: "page_evidence", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At, Reading: record.Reading}) {
				return nil, errors.New("invalid Vision evidence anchor")
			}
			previous.pageEvidence = record.Reading
			attempts[record.ID] = previous
		case "page":
			previous, ok := attempts[record.ID]
			if !ok || previous.record.Kind != "vision" || previous.finished || !paidSends[record.ID] || !sends.approved[sends.paidSendIDs[record.ID]] || !validHex(record.Reading, 64) || previous.pageEvidence != record.Reading {
				return nil, errors.New("invalid OCR page record")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started) {
				return nil, errors.New("invalid OCR page time")
			}
			if record != (ledgerRecord{Kind: "page", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At, Reading: record.Reading}) {
				return nil, errors.New("invalid OCR page record")
			}
			if err := previous.advance("page"); err != nil {
				return nil, err
			}
			previous.finished = true
			previous.reading = record.Reading
			attempts[record.ID] = previous
		case "evidence":
			previous, ok := attempts[record.ID]
			if !ok || (previous.record.Kind != "claude" && previous.record.Kind != "openai") || previous.finished || previous.abandoned || previous.evidence != "" || !paidSends[record.ID] || !sends.approved[sends.paidSendIDs[record.ID]] || !validHex(record.Evidence, 64) {
				return nil, errors.New("invalid checker evidence record")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started) {
				return nil, errors.New("invalid checker evidence time")
			}
			if record != (ledgerRecord{Kind: "evidence", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At, Evidence: record.Evidence}) {
				return nil, errors.New("invalid checker evidence record")
			}
			previous.evidence = record.Evidence
			attempts[record.ID] = previous
		case "not_sent":
			if record != (ledgerRecord{Kind: "not_sent", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, Parent: record.Parent, At: record.At}) {
				return nil, errors.New("invalid unsent OCR record")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			if record.Parent != "" {
				send, ok := sends.sendRecords[record.Parent]
				if !ok || send.Operation == "oauth" || bodylessPreflight(send) || sends.closed[record.Parent] || send.Parent != record.ID || sends.preflightOK[record.Parent] || (record.RunID != send.RunID && sends.approved[record.Parent]) {
					return nil, errors.New("invalid unsent OCR send")
				}
				started, parseErr := utcTime(send.At)
				if parseErr != nil || at.Before(started) {
					return nil, errors.New("invalid unsent OCR time")
				}
				sends.closed[record.Parent] = true
			} else if record.ID == "" || sends.paidSendIDs[record.ID] != "" {
				return nil, errors.New("missing unsent OCR send")
			}
			if record.ID == "" {
				continue
			}
			previous, ok := attempts[record.ID]
			if !ok || previous.finished || previous.abandoned || previous.evidence != "" || previous.pageEvidence != "" || previous.breach != 0 {
				return nil, errors.New("invalid unsent OCR attempt")
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started) {
				return nil, errors.New("invalid unsent OCR time")
			}
			if err := previous.advance("not_sent"); err != nil {
				return nil, err
			}
			previous.finished, previous.cancelled, previous.cost = true, true, 0
			attempts[record.ID] = previous
		case "supersede":
			previous, ok := attempts[record.ID]
			if !ok || previous.superseded {
				return nil, errors.New("invalid OCR supersession")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started) {
				return nil, errors.New("invalid OCR supersession time")
			}
			if record != (ledgerRecord{Kind: "supersede", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At}) {
				return nil, errors.New("invalid OCR supersession")
			}
			if _, err := transitionAttempt(stateDamaged, "supersede"); err != nil {
				return nil, err
			}
			previous.superseded = true
			attempts[record.ID] = previous
		case "vision_failed":
			previous, ok := attempts[record.ID]
			if !ok || previous.record.Kind != "vision" || previous.finished || previous.abandoned || previous.pageEvidence != "" || !paidSends[record.ID] || !sends.approved[sends.paidSendIDs[record.ID]] || (record.Failure != "provider_error" && record.Failure != "invalid_result") {
				return nil, errors.New("invalid Vision failure")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started) {
				return nil, errors.New("invalid Vision failure time")
			}
			if record != (ledgerRecord{Kind: "vision_failed", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At, Failure: record.Failure}) {
				return nil, errors.New("invalid Vision failure")
			}
			if err := previous.advance("vision_failed"); err != nil {
				return nil, err
			}
			previous.finished, previous.failure = true, record.Failure
			attempts[record.ID] = previous
		case "unpriced":
			previous, ok := attempts[record.ID]
			if !ok || (previous.record.Kind != "claude" && previous.record.Kind != "openai") || previous.finished || previous.abandoned || previous.evidence == "" || record.Evidence != previous.evidence {
				return nil, errors.New("invalid unpriced OCR attempt")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started) {
				return nil, errors.New("invalid unpriced OCR time")
			}
			if record != (ledgerRecord{Kind: "unpriced", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At, Evidence: record.Evidence}) {
				return nil, errors.New("invalid unpriced OCR record")
			}
			if err := previous.advance("unpriced"); err != nil {
				return nil, err
			}
			previous.finished, previous.failure = true, "unexpected_cache"
			if previous.record.Kind == "openai" {
				previous.failure = "unpriced_usage"
			}
			attempts[record.ID] = previous
		case "uncertain":
			previous, ok := attempts[record.ID]
			if !ok || previous.finished || previous.abandoned || previous.uncertain {
				return nil, errors.New("invalid uncertain OCR attempt")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started) {
				return nil, errors.New("invalid OCR uncertainty time")
			}
			if record != (ledgerRecord{Kind: "uncertain", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At}) {
				return nil, errors.New("invalid uncertain OCR record")
			}
			if err := previous.advance("uncertain"); err != nil {
				return nil, err
			}
			previous.uncertain = true
			attempts[record.ID] = previous
		case "complete", "abandon":
			previous, ok := attempts[record.ID]
			if !ok || (record.Kind == "complete" && previous.record.Kind != "claude" && previous.record.Kind != "openai") || previous.abandoned || previous.finished {
				return nil, errors.New("invalid OCR resolution")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started) {
				return nil, errors.New("invalid OCR resolution time")
			}
			if record.Code != "" || record.Version != "" || record.PDF != "" || record.TermsID != "" || record.TermsDigest != "" || record.LedgerID != "" || record.Protocol != "" || record.Reserved != 0 || record.Units != 0 || record.Bundle != "" || record.Page != 0 || record.Image != "" || record.Reading != "" || record.Operation != "" || record.Parent != "" || record.CheckKey != "" || record.InputDigest != "" || record.PreflightID != "" || record.OverrunApproval != "" {
				return nil, errors.New("invalid OCR resolution")
			}
			if record.Kind == "abandon" {
				if strings.TrimSpace(record.Account) == "" || record.Cost != 0 || record.Input != 0 || record.Output != 0 || record.Evidence != "" || record.Failure != "" {
					return nil, errors.New("invalid OCR abandonment")
				}
				if err := previous.advance("abandon"); err != nil {
					return nil, err
				}
				previous.abandoned = true
			} else {
				if !paidSends[record.ID] {
					return nil, errors.New("checker result has no send")
				}
				if !validHex(record.Evidence, 64) || record.Evidence != previous.evidence || (record.Failure != "" && record.Failure != "invalid_result" && record.Failure != "checker_error") {
					return nil, errors.New("invalid checker evidence reference")
				}
				if previous.record.Kind == "openai" {
					if record.Usage == nil || record != (ledgerRecord{Kind: "complete", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At, Cost: record.Cost, Evidence: record.Evidence, Failure: record.Failure, Usage: record.Usage}) {
						return nil, errors.New("invalid OpenAI completion")
					}
					usage := *record.Usage
					usage.Final = true
					if (usage.Input > previous.record.AdmittedInputTokens) != (previous.breach != 0) || (previous.breach != 0 && previous.breach != usage.Input) {
						return nil, errors.New("OpenAI breach does not match usage")
					}
					cost, ok := openAIPrice(usage)
					if !ok || cost != record.Cost || (record.Failure == "" && (!validOpenAIResultUsage("completed", usage, previous.record.AdmittedInputTokens) || cost > previous.record.Reserved)) {
						return nil, errors.New("invalid OCR cost")
					}
					usage.Final = false
					usage.InputValid = false
					previous.usage = &usage
				} else {
					cost, costErr := checkerCost(record.Input, record.Output)
					if record.Usage != nil || record.Account != "" || costErr != nil || record.Cost != cost {
						return nil, errors.New("invalid OCR cost")
					}
				}
				event := "success"
				if record.Failure != "" {
					event = "failure"
				}
				if record.Cost > previous.record.Reserved || previous.breach != 0 {
					event = "overrun"
				}
				if err := previous.advance(event); err != nil {
					return nil, err
				}
				previous.finished = true
				previous.cost = record.Cost
				previous.evidence = record.Evidence
				previous.failure = record.Failure
			}
			attempts[record.ID] = previous
		default:
			return nil, errors.New("unknown OCR ledger record")
		}
	}
	return attempts, nil
}
