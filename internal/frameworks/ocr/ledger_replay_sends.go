package ocr

import (
	"errors"
	"time"
)

const openAITermsID = "openai-api-standard-2026-11-29"

func bodylessPreflight(record ledgerRecord) bool {
	return record.Operation == "preflight" && record.TermsID == openAITermsID
}

type sendReplay struct {
	sendIDs     map[string]bool
	sendRecords map[string]ledgerRecord
	approved    map[string]bool
	approvalAt  map[string]time.Time
	closed      map[string]bool
	paidSends   map[string]bool
	paidSendIDs map[string]string
	oauthRuns   map[string]bool
	preflights  map[string]ledgerRecord
	preflightOK map[string]bool
	preflightAt map[string]time.Time
	consumed    map[string]bool
	refusals    map[string]ledgerRecord
	providers   map[string]string
	stopped     map[string]bool
	switches    map[string]string
}

func (s *sendReplay) apply(record ledgerRecord, attempts map[string]ledgerAttempt) error {
	sendIDs, sendRecords, approved := s.sendIDs, s.sendRecords, s.approved
	paidSends, oauthRuns, preflights := s.paidSends, s.oauthRuns, s.preflights
	switch record.Kind {
	case "send":
		if !validHex(record.ID, 32) || sendIDs[record.ID] || !validHex(record.PDF, 64) || record.Code == "" || record.Version == "" {
			return errors.New("invalid OCR send record")
		}
		if _, exists := attempts[record.ID]; exists {
			return errors.New("duplicate OCR send ID")
		}
		if _, err := utcTime(record.At); err != nil {
			return err
		}
		if record != (ledgerRecord{Kind: "send", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, Parent: record.Parent, Operation: record.Operation, CheckKey: record.CheckKey, InputDigest: record.InputDigest, PreflightID: record.PreflightID, SwitchedAfterSHA256: record.SwitchedAfterSHA256, Code: record.Code, Version: record.Version, PDF: record.PDF, TermsID: record.TermsID, TermsDigest: record.TermsDigest, At: record.At}) {
			return errors.New("invalid OCR send record")
		}
		if record.Operation != "preflight" && record.Operation != "count" && record.Operation != "vision" && record.Operation != "checker" && record.Operation != "oauth" {
			return errors.New("invalid OCR send operation")
		}
		if record.Operation == "preflight" {
			if err := s.validateSwitch(record); err != nil {
				return err
			}
		} else if record.Operation != "count" && record.Operation != "checker" && record.SwitchedAfterSHA256 != "" {
			return errors.New("invalid switch binding")
		}
		if record.Operation == "count" || record.Operation == "checker" {
			if err := s.validateSwitch(record); err != nil {
				return err
			}
		}
		if record.Operation == "count" {
			if err := s.consumePreflight(record); err != nil {
				return err
			}
		}
		if record.Operation != "count" && record.Operation != "checker" && record.PreflightID != "" {
			return errors.New("invalid preflight binding")
		}
		if (record.Operation == "count" || record.Operation == "checker") && (!validHex(record.CheckKey, 64) || !validHex(record.InputDigest, 64)) {
			return errors.New("missing checker audit key")
		}
		if (record.Operation == "vision" || record.Operation == "oauth") && (record.CheckKey != "" || record.InputDigest != "") {
			return errors.New("invalid Vision audit key")
		}
		if record.Operation == "preflight" && ((record.CheckKey == "" && record.InputDigest != "") || (record.CheckKey != "" && (!validHex(record.CheckKey, 64) || !validHex(record.InputDigest, 64)))) {
			return errors.New("invalid checker audit key")
		}
		if record.Operation == "oauth" {
			if record.TermsID != "" || record.TermsDigest != "" || record.Parent != "" {
				return errors.New("invalid OAuth audit")
			}
		} else if record.TermsID == "" || !validHex(record.TermsDigest, 64) {
			return errors.New("invalid OCR send terms")
		}
		if record.Parent != "" {
			if record.Operation == "preflight" || record.Operation == "count" {
				return errors.New("preparation cannot have an attempt parent")
			}
			parent, ok := attempts[record.Parent]
			if !ok || parent.finished || parent.abandoned || parent.uncertain || parent.record.Code != record.Code || parent.record.Version != record.Version || parent.record.PDF != record.PDF || parent.record.RunID != record.RunID {
				return errors.New("invalid OCR send parent")
			}
			if parent.record.Kind == "vision" && (record.Operation == "preflight" || record.Operation == "count" || record.Operation == "checker") {
				return errors.New("invalid Vision send operation")
			}
			if (parent.record.Kind == "claude" || parent.record.Kind == "openai") && (record.CheckKey != parent.record.CheckKey || record.InputDigest != parent.record.InputDigest || record.PreflightID != parent.record.PreflightID || record.SwitchedAfterSHA256 != parent.record.SwitchedAfterSHA256) {
				return errors.New("checker audit key mismatch")
			}
			if record.Operation == "oauth" && parent.record.Kind != "vision" {
				return errors.New("invalid OAuth parent")
			}
			at, _ := utcTime(record.At)
			started, _ := utcTime(parent.record.At)
			if at.Before(started) {
				return errors.New("OCR send precedes attempt")
			}
			if record.Operation == "vision" || record.Operation == "checker" {
				kind := "vision"
				if record.Operation == "checker" {
					kind = "claude"
				}
				if record.Operation == "checker" && parent.record.Kind == "openai" {
					kind = "openai"
				}
				if parent.record.Kind != kind || parent.record.TermsID != record.TermsID || parent.record.TermsDigest != record.TermsDigest || paidSends[record.Parent] {
					return errors.New("invalid OCR paid send")
				}
				paidSends[record.Parent] = true
				s.paidSendIDs[record.Parent] = record.ID
			}
		} else if record.Operation == "vision" || record.Operation == "checker" {
			return errors.New("OCR send requires debit")
		}
		if record.Operation == "oauth" {
			oauthRuns[record.RunID] = true
		}
		if record.Operation == "preflight" {
			preflights[record.ID] = record
		}
		sendIDs[record.ID] = true
		sendRecords[record.ID] = record
	case "body_approved":
		send, ok := sendRecords[record.Parent]
		if !ok || send.Operation == "oauth" || bodylessPreflight(send) || s.closed[record.Parent] || approved[record.Parent] || send.RunID != record.RunID || send.TermsDigest != record.TermsDigest {
			return errors.New("invalid OCR body approval")
		}
		at, err := utcTime(record.At)
		if err != nil {
			return err
		}
		started, err := utcTime(send.At)
		if err != nil || at.Before(started) {
			return errors.New("invalid OCR body approval time")
		}
		if record != (ledgerRecord{Kind: "body_approved", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, Parent: record.Parent, TermsDigest: record.TermsDigest, At: record.At}) {
			return errors.New("invalid OCR body approval")
		}
		approved[record.Parent] = true
		s.approvalAt[record.Parent] = at
	case "preflight_ok":
		preflight, ok := preflights[record.Parent]
		if !ok || (!bodylessPreflight(preflight) && !approved[record.Parent]) || s.closed[record.Parent] || s.preflightOK[record.Parent] || preflight.RunID != record.RunID || preflight.SwitchedAfterSHA256 != record.SwitchedAfterSHA256 {
			return errors.New("invalid preflight success")
		}
		if err := s.validateSwitch(preflight); err != nil {
			return err
		}
		at, err := utcTime(record.At)
		if err != nil {
			return err
		}
		started, err := utcTime(preflight.At)
		if err != nil || at.Before(started) || at.Before(s.approvalAt[record.Parent]) {
			return errors.New("invalid preflight success time")
		}
		if record != (ledgerRecord{Kind: "preflight_ok", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, Parent: record.Parent, SwitchedAfterSHA256: record.SwitchedAfterSHA256, At: record.At}) {
			return errors.New("invalid preflight success")
		}
		s.preflightOK[record.Parent] = true
		s.preflightAt[record.Parent] = at

	}
	return nil
}

func (s *sendReplay) consumePreflight(record ledgerRecord) error {
	preflight, ok := s.preflights[record.PreflightID]
	if !ok || !s.preflightOK[record.PreflightID] || s.consumed[record.PreflightID] || preflight.RunID != record.RunID || preflight.Code != record.Code || preflight.Version != record.Version || preflight.PDF != record.PDF || preflight.TermsID != record.TermsID || preflight.TermsDigest != record.TermsDigest || preflight.CheckKey != record.CheckKey || preflight.InputDigest != record.InputDigest || preflight.SwitchedAfterSHA256 != record.SwitchedAfterSHA256 {
		return errors.New("missing checker preparation")
	}
	validProvider := false
	switch {
	case record.Kind == "openai":
		validProvider = bodylessPreflight(preflight)
	case record.Kind == "claude", record.Kind == "send" && record.Operation == "count":
		validProvider = !bodylessPreflight(preflight)
	}
	if preflight.Operation != "preflight" || !validProvider {
		return errors.New("invalid checker preflight")
	}
	at, err := utcTime(record.At)
	if err != nil {
		return err
	}
	started, err := utcTime(preflight.At)
	if err != nil || at.Before(started) || at.Before(s.preflightAt[record.PreflightID]) {
		return errors.New("checker preparation is later than debit")
	}
	s.consumed[record.PreflightID] = true
	return nil
}
