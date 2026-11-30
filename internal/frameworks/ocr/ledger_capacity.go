package ocr

import (
	"encoding/json"
	"errors"
	"reflect"
)

const maxLedgerBytes int64 = 32 * 1024 * 1024
const maxLedgerRecordBytes = 128 * 1024
const attemptLedgerReserve int64 = 16 * 1024
const freeSendReserve int64 = 2048

func validateRecordBounds(record ledgerRecord) error {
	if record.Usage != nil && (len(record.Usage.Model) > 256 || len(record.Usage.ServiceTier) > 256 || len(record.Usage.PriceVersion) > 256) {
		return errors.New("OCR ledger field exceeds bound")
	}
	v := reflect.ValueOf(record)
	typ := v.Type()
	for i := 0; i < v.NumField(); i++ {
		if v.Field(i).Kind() != reflect.String {
			continue
		}
		limit := 256
		if typ.Field(i).Name == "WorkRoot" {
			limit = 4096
		}
		if len(v.Field(i).String()) > limit {
			return errors.New("OCR ledger field exceeds bound")
		}
	}
	encoded, err := json.Marshal(record)
	if err != nil || len(encoded) > maxLedgerRecordBytes {
		return errors.New("OCR ledger record exceeds bound")
	}
	return nil
}

func reservedLedgerBytes(records []ledgerRecord) (int64, error) {
	remaining := map[string]int64{}
	freeSends := map[string]int64{}
	bodylessRuns := map[string]string{}
	preflightSends := map[string]bool{}
	approvedRuns := map[string]string{}
	sendOwners := map[string]string{}
	lastRun := ""
	for _, record := range records {
		if record.RunID != lastRun {
			for id := range bodylessRuns {
				delete(freeSends, id)
				delete(bodylessRuns, id)
			}
			for id := range approvedRuns {
				delete(freeSends, id)
				delete(approvedRuns, id)
			}
			lastRun = record.RunID
		}
		if err := validateRecordBounds(record); err != nil {
			return 0, err
		}
		if record.Kind == "vision" || record.Kind == "claude" || record.Kind == "openai" {
			remaining[record.ID] = attemptLedgerReserve
			continue
		}
		if record.Kind == "send" && record.Parent == "" && (record.Operation == "preflight" || record.Operation == "count") {
			freeSends[record.ID] = freeSendReserve
			preflightSends[record.ID] = record.Operation == "preflight"
			if bodylessPreflight(record) {
				bodylessRuns[record.ID] = record.RunID
			}
			continue
		}
		if record.Kind == "body_approved" && freeSends[record.Parent] > 0 && preflightSends[record.Parent] {
			encoded, err := json.Marshal(record)
			if err != nil || int64(len(encoded)+1) >= freeSends[record.Parent] {
				return 0, errors.New("OCR free send reservation exhausted")
			}
			freeSends[record.Parent] -= int64(len(encoded) + 1)
			approvedRuns[record.Parent] = record.RunID
			continue
		}
		if (record.Kind == "body_approved" || record.Kind == "not_sent" || record.Kind == "preflight_ok") && freeSends[record.Parent] > 0 {
			delete(approvedRuns, record.Parent)
			delete(freeSends, record.Parent)
			delete(bodylessRuns, record.Parent)
			continue
		}
		owner := ""
		switch record.Kind {
		case "send":
			if _, ok := remaining[record.Parent]; ok {
				owner = record.Parent
				sendOwners[record.ID] = owner
			}
		case "body_approved":
			owner = sendOwners[record.Parent]
		case "page_evidence", "page", "evidence", "input_bound_breach", "complete", "not_sent", "uncertain", "abandon", "vision_failed", "unpriced", "overrun", "supersede":
			owner = record.ID
		}
		if owner == "" {
			continue
		}
		reserved, ok := remaining[owner]
		if !ok {
			continue
		}
		encoded, err := json.Marshal(record)
		if err != nil {
			return 0, errors.New("cannot calculate OCR ledger reservation")
		}
		reserved -= int64(len(encoded) + 1)
		if reserved < 0 {
			return 0, errors.New("OCR ledger reservation exhausted")
		}
		switch record.Kind {
		case "page", "complete", "not_sent", "abandon", "vision_failed", "unpriced", "overrun", "supersede":
			delete(remaining, owner)
		default:
			remaining[owner] = reserved
		}
	}
	var total int64
	for _, size := range freeSends {
		total += size
	}
	for _, size := range remaining {
		total += size
	}
	return total, nil
}

func (l *ledger) checkCapacity(record ledgerRecord, records []ledgerRecord, length int) error {
	if err := validateRecordBounds(record); err != nil {
		return err
	}
	reserved, err := reservedLedgerBytes(records)
	if err != nil {
		return err
	}
	info, err := l.file.Stat()
	if err != nil {
		return errors.New("cannot inspect OCR ledger size")
	}
	limit := l.sizeLimit
	if limit <= 0 || limit > maxLedgerBytes {
		limit = maxLedgerBytes
	}
	if info.Size() > limit || int64(length) > limit-info.Size() || reserved > limit-info.Size()-int64(length) {
		return errors.New("OCR ledger capacity exhausted")
	}
	return nil
}
