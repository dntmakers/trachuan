package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

func nextLedgerLine(data []byte) ([]byte, []byte, error) {
	limit := min(len(data), maxLedgerRecordBytes+1)
	end := bytes.IndexByte(data[:limit], '\n')
	if end <= 0 {
		return nil, nil, errors.New("invalid OCR ledger record")
	}
	return data[:end], data[end+1:], nil
}

type verifiedRecords struct {
	id      string
	records []ledgerRecord
}

func readLedger(data []byte, id, work string, approvals approvalReader) (*verifiedRecords, string, error) {
	if len(data) == 0 || int64(len(data)) > maxLedgerBytes || data[len(data)-1] != '\n' {
		return nil, "", errors.New("damaged OCR ledger")
	}
	var records []ledgerRecord
	head := ""
	remaining := data
	for i := 0; len(remaining) > 0; i++ {
		line, rest, lineErr := nextLedgerLine(remaining)
		if lineErr != nil {
			return nil, "", lineErr
		}
		remaining = rest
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
		if err := validateRecordBounds(record); err != nil {
			return nil, "", err
		}
		if record.Sequence != uint64(i) {
			return nil, "", errors.New("invalid OCR ledger sequence")
		}
		if i == 0 {
			if !validHex(record.RunID, 32) || !validHex(id, 32) || record.Kind != "init" || record.Protocol != "body_approval_v1" || record.LedgerID != id || record.WorkRoot != work {
				return nil, "", errors.New("invalid OCR ledger identity")
			}
			if _, err := utcTime(record.At); err != nil {
				return nil, "", err
			}
			if record != (ledgerRecord{Kind: "init", Protocol: record.Protocol, RunID: record.RunID, Sequence: 0, LedgerID: id, WorkRoot: work, At: record.At}) {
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
	if err := verifyOverrunRecords(approvals, records); err != nil {
		return nil, "", err
	}
	reserved, err := reservedLedgerBytes(records)
	if err != nil || reserved > maxLedgerBytes-int64(len(data)) {
		return nil, "", errors.New("invalid OCR ledger reservation")
	}
	return &verifiedRecords{id: id, records: records}, head, nil
}
