package ocr

import (
	"encoding/json"
	"errors"
)

func (l *ledger) checkAppendBatch(batch []ledgerRecord) error {
	records := append([]ledgerRecord(nil), l.records...)
	head := l.head
	length := 0
	for _, record := range batch {
		record.RunID = l.runID
		record.Previous = head
		record.Sequence = uint64(len(records))
		records = append(records, record)
		if _, err := replayLedger(records); err != nil {
			return err
		}
		if err := verifyOverrunRecords(liveApprovalReader(l.work), records); err != nil {
			return err
		}
		encoded, err := json.Marshal(record)
		if err != nil {
			return errors.New("cannot encode OCR ledger record")
		}
		length += len(encoded) + 1
		if err = l.checkCapacity(record, records, length); err != nil {
			return err
		}
		head = hashLine(encoded)
	}
	return nil
}
