package ocr

import (
	"bytes"
	"encoding/json"
)

type ledgerRecordJSON ledgerRecord

func (record ledgerRecord) MarshalJSON() ([]byte, error) {
	if record.Kind == "agent_check" {
		return encodeAgentLedgerRecord(record)
	}
	if record.Kind == "ocr_correction" {
		return encodeCorrectionLedgerRecord(record)
	}
	data, err := json.Marshal(ledgerRecordJSON(record))
	if err != nil || record.Kind != "complete" || record.Usage == nil || record.Cost != 0 {
		return data, err
	}
	for _, field := range []string{`input_tokens`, `output_tokens`, `account`, `bundle`, `page`, `image_sha256`, `reading_sha256`, `operation`, `parent`, `check_key`, `input_sha256`, `preflight_id`, `overrun_approval_sha256`, `evidence_sha256`, `failure`, `usage`} {
		index := bytes.Index(data, []byte(`,"`+field+`":`))
		if index >= 0 {
			result := make([]byte, 0, len(data)+20)
			result = append(result, data[:index]...)
			result = append(result, `,"cost_microusd":0`...)
			result = append(result, data[index:]...)
			return result, nil
		}
	}
	return data, nil
}
