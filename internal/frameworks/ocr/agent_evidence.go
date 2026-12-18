package ocr

import (
	"encoding/json"
	"errors"
)

type agentEvidence struct {
	SchemaVersion int             `json:"schema_version"`
	RunID         string          `json:"run_id"`
	CheckKey      string          `json:"check_key"`
	InputSHA256   string          `json:"input_sha256"`
	ModelID       string          `json:"model_id"`
	BatchesSHA256 string          `json:"batches_sha256"`
	Receipts      []agentReceipt  `json:"receipts"`
	Replies       []fileReference `json:"replies"`
	Result        validatedCheck  `json:"result"`
}

func encodeAgentEvidence(e agentEvidence) ([]byte, error) {
	data, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	if len(data) > maxCheckEvidenceBytes {
		return nil, errors.New("agent evidence exceeds size limit")
	}
	return data, nil
}
