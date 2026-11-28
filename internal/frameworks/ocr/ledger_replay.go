package ocr

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

const claudeReservation = int64(4_640_000)

type ledgerAttempt struct {
	record              ledgerRecord
	finished, abandoned bool
	uncertain           bool
	cost                int64
	reading             string
	evidence            string
	failure             string
	cancelled           bool
}

type pageIdentity struct {
	Bundle      string
	Page        int
	Image       string
	CheckKey    string
	InputDigest string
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

func readLedger(data []byte, id, work string) ([]ledgerRecord, string, error) {
	if len(data) == 0 || data[len(data)-1] != '\n' {
		return nil, "", errors.New("damaged OCR ledger")
	}
	lines := bytes.Split(data[:len(data)-1], []byte{'\n'})
	records := make([]ledgerRecord, 0, len(lines))
	head := ""
	for i, line := range lines {
		var record ledgerRecord
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if dec.Decode(&record) != nil {
			return nil, "", errors.New("invalid OCR ledger record")
		}
		var extra any
		if dec.Decode(&extra) != io.EOF {
			return nil, "", errors.New("invalid OCR ledger record")
		}
		encoded, err := json.Marshal(record)
		if err != nil || !bytes.Equal(encoded, line) {
			return nil, "", errors.New("invalid OCR ledger record")
		}
		if record.Sequence != uint64(i) {
			return nil, "", errors.New("invalid OCR ledger sequence")
		}
		if i == 0 {
			if !validHex(id, 32) || record.Kind != "init" || record.LedgerID != id || record.WorkRoot != work {
				return nil, "", errors.New("invalid OCR ledger identity")
			}
			if _, err := utcTime(record.At); err != nil {
				return nil, "", err
			}
			if record != (ledgerRecord{Kind: "init", Sequence: 0, LedgerID: id, WorkRoot: work, At: record.At}) {
				return nil, "", errors.New("invalid OCR ledger genesis")
			}
		} else if record.WorkRoot != "" || record.Previous != head {
			return nil, "", errors.New("broken OCR ledger history")
		}
		records = append(records, record)
		head = hashLine(line)
	}
	if _, err := replayLedger(records); err != nil {
		return nil, "", err
	}
	return records, head, nil
}
func replayLedger(records []ledgerRecord) (map[string]ledgerAttempt, error) {
	attempts := map[string]ledgerAttempt{}
	sendIDs := map[string]bool{}
	paidSends := map[string]bool{}
	for i, record := range records {
		if i == 0 {
			continue
		}
		switch record.Kind {
		case "vision", "claude":
			if !validHex(record.ID, 32) || !validHex(record.PDF, 64) || !validHex(record.TermsDigest, 64) || record.Code == "" || record.Version == "" || record.TermsID == "" || record.LedgerID != "" || record.Cost != 0 || record.Input != 0 || record.Output != 0 || record.Account != "" || record.Operation != "" || record.Parent != "" {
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
			if record.Kind == "claude" && (record.Bundle != "" || record.Page != 0 || record.Image != "" || !validHex(record.CheckKey, 64) || !validHex(record.InputDigest, 64)) {
				return nil, errors.New("invalid checker attempt")
			}
			if (record.Kind == "vision" && (record.Reserved != 0 || record.Units != 1)) || (record.Kind == "claude" && (record.Reserved != claudeReservation || record.Units != 0)) {
				return nil, errors.New("invalid OCR reservation")
			}
			for _, prior := range attempts {
				if record.Kind == "vision" && prior.record.Kind == "vision" && prior.record.Bundle == record.Bundle && prior.record.Page == record.Page {
					if prior.record.Code != record.Code || prior.record.Version != record.Version || prior.record.PDF != record.PDF || prior.record.Image != record.Image || prior.record.TermsID != record.TermsID || prior.record.TermsDigest != record.TermsDigest || (prior.finished && !prior.cancelled) {
						return nil, errors.New("duplicate or mismatched Vision page attempt")
					}
				}
				if record.Kind == "claude" && prior.record.Kind == "claude" && prior.record.Code == record.Code && prior.record.Version == record.Version && prior.record.PDF == record.PDF && prior.record.CheckKey == record.CheckKey && !prior.abandoned && !prior.cancelled {
					return nil, errors.New("duplicate checker attempt")
				}
			}
			attempts[record.ID] = ledgerAttempt{record: record, cost: record.Reserved}
		case "send":
			if !validHex(record.ID, 32) || sendIDs[record.ID] || !validHex(record.PDF, 64) || record.Code == "" || record.Version == "" {
				return nil, errors.New("invalid OCR send record")
			}
			if _, exists := attempts[record.ID]; exists {
				return nil, errors.New("duplicate OCR send ID")
			}
			if _, err := utcTime(record.At); err != nil {
				return nil, err
			}
			if record != (ledgerRecord{Kind: "send", Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, Parent: record.Parent, Operation: record.Operation, CheckKey: record.CheckKey, InputDigest: record.InputDigest, Code: record.Code, Version: record.Version, PDF: record.PDF, TermsID: record.TermsID, TermsDigest: record.TermsDigest, At: record.At}) {
				return nil, errors.New("invalid OCR send record")
			}
			if record.Operation != "preflight" && record.Operation != "count" && record.Operation != "vision" && record.Operation != "checker" && record.Operation != "oauth" {
				return nil, errors.New("invalid OCR send operation")
			}
			if record.Operation == "count" || record.Operation == "checker" {
				if i < 2 {
					return nil, errors.New("missing checker preflight")
				}
				preflight := records[i-1]
				if preflight.Kind != "send" || preflight.Operation != "preflight" || preflight.Parent != record.Parent || preflight.Code != record.Code || preflight.Version != record.Version || preflight.PDF != record.PDF || preflight.TermsID != record.TermsID || preflight.TermsDigest != record.TermsDigest || preflight.CheckKey != record.CheckKey || preflight.InputDigest != record.InputDigest {
					return nil, errors.New("missing checker preflight")
				}
			}
			if (record.Operation == "count" || record.Operation == "checker") && (!validHex(record.CheckKey, 64) || !validHex(record.InputDigest, 64)) {
				return nil, errors.New("missing checker audit key")
			}
			if (record.Operation == "vision" || record.Operation == "oauth") && (record.CheckKey != "" || record.InputDigest != "") {
				return nil, errors.New("invalid Vision audit key")
			}
			if record.Operation == "preflight" && ((record.CheckKey == "" && record.InputDigest != "") || (record.CheckKey != "" && (!validHex(record.CheckKey, 64) || !validHex(record.InputDigest, 64)))) {
				return nil, errors.New("invalid checker audit key")
			}
			if record.Operation == "oauth" {
				if record.TermsID != "" || record.TermsDigest != "" || record.Parent == "" {
					return nil, errors.New("invalid OAuth audit")
				}
			} else if record.TermsID == "" || !validHex(record.TermsDigest, 64) {
				return nil, errors.New("invalid OCR send terms")
			}
			if record.Parent != "" {
				parent, ok := attempts[record.Parent]
				if !ok || parent.finished || parent.abandoned || parent.uncertain || parent.record.Code != record.Code || parent.record.Version != record.Version || parent.record.PDF != record.PDF {
					return nil, errors.New("invalid OCR send parent")
				}
				if parent.record.Kind == "vision" && (record.Operation == "preflight" || record.Operation == "count" || record.Operation == "checker") {
					return nil, errors.New("invalid Vision send operation")
				}
				if parent.record.Kind == "claude" && (record.CheckKey != parent.record.CheckKey || record.InputDigest != parent.record.InputDigest) {
					return nil, errors.New("checker audit key mismatch")
				}
				if record.Operation == "oauth" && parent.record.Kind != "vision" {
					return nil, errors.New("invalid OAuth parent")
				}
				at, _ := utcTime(record.At)
				started, _ := utcTime(parent.record.At)
				if at.Before(started) {
					return nil, errors.New("OCR send precedes attempt")
				}
				if record.Operation == "vision" || record.Operation == "checker" {
					kind := "vision"
					if record.Operation == "checker" {
						kind = "claude"
					}
					if parent.record.Kind != kind || parent.record.TermsID != record.TermsID || parent.record.TermsDigest != record.TermsDigest || paidSends[record.Parent] {
						return nil, errors.New("invalid OCR paid send")
					}
					paidSends[record.Parent] = true
				}
			} else if record.Operation == "vision" || record.Operation == "checker" {
				return nil, errors.New("OCR send requires debit")
			}
			sendIDs[record.ID] = true
		case "page":
			previous, ok := attempts[record.ID]
			if !ok || previous.record.Kind != "vision" || previous.finished || !paidSends[record.ID] || !validHex(record.Reading, 64) {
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
			if record != (ledgerRecord{Kind: "page", Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At, Reading: record.Reading}) {
				return nil, errors.New("invalid OCR page record")
			}
			previous.finished = true
			previous.reading = record.Reading
			attempts[record.ID] = previous
		case "evidence":
			previous, ok := attempts[record.ID]
			if !ok || previous.record.Kind != "claude" || previous.finished || previous.abandoned || previous.evidence != "" || !paidSends[record.ID] || !validHex(record.Evidence, 64) {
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
			if record != (ledgerRecord{Kind: "evidence", Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At, Evidence: record.Evidence}) {
				return nil, errors.New("invalid checker evidence record")
			}
			previous.evidence = record.Evidence
			attempts[record.ID] = previous
		case "not_sent":
			previous, ok := attempts[record.ID]
			if !ok || (previous.record.Kind != "claude" && previous.record.Kind != "vision") || previous.finished || previous.abandoned || previous.uncertain || previous.evidence != "" {
				return nil, errors.New("invalid unsent OCR attempt")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started) {
				return nil, errors.New("invalid checker cancellation time")
			}
			if record != (ledgerRecord{Kind: "not_sent", Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At}) {
				return nil, errors.New("invalid checker cancellation")
			}
			previous.finished = true
			previous.cancelled = true
			previous.cost = 0
			attempts[record.ID] = previous
		case "uncertain":
			previous, ok := attempts[record.ID]
			if !ok || previous.record.Kind != "claude" || previous.finished || previous.abandoned || previous.uncertain {
				return nil, errors.New("invalid uncertain OCR attempt")
			}
			at, err := utcTime(record.At)
			if err != nil {
				return nil, err
			}
			started, err := utcTime(previous.record.At)
			if err != nil || at.Before(started.Add(10*time.Minute)) {
				return nil, errors.New("invalid OCR uncertainty time")
			}
			if record != (ledgerRecord{Kind: "uncertain", Sequence: record.Sequence, Previous: record.Previous, ID: record.ID, At: record.At}) {
				return nil, errors.New("invalid uncertain OCR record")
			}
			previous.uncertain = true
			attempts[record.ID] = previous
		case "complete", "abandon":
			previous, ok := attempts[record.ID]
			if !ok || previous.record.Kind != "claude" || previous.abandoned || previous.finished {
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
			if record.Code != "" || record.Version != "" || record.PDF != "" || record.TermsID != "" || record.TermsDigest != "" || record.LedgerID != "" || record.Reserved != 0 || record.Units != 0 || record.Bundle != "" || record.Page != 0 || record.Image != "" || record.Reading != "" || record.Operation != "" || record.Parent != "" || record.CheckKey != "" || record.InputDigest != "" {
				return nil, errors.New("invalid OCR resolution")
			}
			if record.Kind == "abandon" {
				if strings.TrimSpace(record.Account) == "" || record.Cost != 0 || record.Input != 0 || record.Output != 0 || record.Evidence != "" || record.Failure != "" {
					return nil, errors.New("invalid OCR abandonment")
				}
				previous.abandoned = true
			} else {
				if !paidSends[record.ID] {
					return nil, errors.New("checker result has no send")
				}
				if !validHex(record.Evidence, 64) || record.Evidence != previous.evidence || (record.Failure != "" && record.Failure != "invalid_result" && record.Failure != "checker_error") {
					return nil, errors.New("invalid checker evidence reference")
				}
				cost, costErr := checkerCost(record.Input, record.Output)
				if record.Account != "" || costErr != nil || record.Cost != cost {
					return nil, errors.New("invalid OCR cost")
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
