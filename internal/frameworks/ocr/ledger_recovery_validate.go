package ocr

import (
	"encoding/json"
	"errors"
)

func (l *ledger) validateRecoveryPlan(plan *recoveryPlan) error {
	info, err := l.file.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	limit := l.sizeLimit
	if limit <= 0 || limit > maxLedgerBytes {
		limit = maxLedgerBytes
	}
	head := l.head
	records := append([]ledgerRecord(nil), l.records...)
	actions := make([]ledgerRecord, 0, len(plan.results)+len(plan.unsent)+len(plan.uncertain))
	actions = append(actions, plan.results...)
	actions = append(actions, plan.unsent...)
	actions = append(actions, plan.uncertain...)
	for _, record := range actions {
		record.RunID, record.Previous, record.Sequence = l.runID, head, uint64(len(records))
		if err := validateRecordBounds(record); err != nil {
			return err
		}
		records = append(records, record)
		if _, err := replayLedger(records); err != nil {
			return err
		}
		if err := verifyOverrunRecords(liveApprovalReader(l.work), records); err != nil {
			return err
		}
		data, err := json.Marshal(record)
		if err != nil {
			return err
		}
		size += int64(len(data) + 1)
		reserved, err := reservedLedgerBytes(records)
		if err != nil || size > limit || reserved > limit-size {
			return errors.New("OCR ledger capacity exhausted")
		}
		head = hashLine(data)
	}
	return nil
}
