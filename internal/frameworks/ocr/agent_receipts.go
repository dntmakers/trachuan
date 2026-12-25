package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"
)

type agentReceipt struct {
	Batch        int    `json:"batch"`
	ModelID      string `json:"model_id"`
	SHA256       string `json:"sha256"`
	Size         int64  `json:"size"`
	DispatchedAt string `json:"dispatched_at"`
}

func validateAgentReceipts(raw []byte, replies [][]byte, start, end time.Time) ([]agentReceipt, string, error) {
	invalid := func() ([]agentReceipt, string, error) { return nil, "", errors.New("invalid agent receipts") }
	if len(replies) == 0 || len(replies) > 63 || len(raw) > 63*2048 || !start.Before(end) {
		return invalid()
	}
	if len(raw) == 0 {
		failures := make([]error, len(replies))
		for i := range failures {
			failures[i] = &AgentBatchError{Batch: i + 1, Err: errors.New("missing agent receipt")}
		}
		return nil, "", errors.Join(failures...)
	}
	if raw[len(raw)-1] != '\n' {
		return invalid()
	}
	lines := bytes.Split(raw[:len(raw)-1], []byte{'\n'})
	result := make([]agentReceipt, len(replies))
	seen := make([]bool, len(replies))
	model := ""
	failed := make([]bool, len(replies))
	for _, line := range lines {
		var receipt agentReceipt
		if !validBundleJSON(line) || json.Unmarshal(line, &receipt) != nil {
			return invalid()
		}
		canonical, err := json.Marshal(receipt)
		if err != nil || !bytes.Equal(canonical, line) || receipt.Batch < 1 || receipt.Batch > len(replies) {
			return invalid()
		}
		if seen[receipt.Batch-1] {
			failed[receipt.Batch-1] = true
		}
		reply := replies[receipt.Batch-1]
		dispatched, err := utcTime(receipt.DispatchedAt)
		if err != nil || dispatched.Before(start) || !dispatched.Before(end) || len(reply) == 0 || len(reply) > maxCorrectionReplyBytes || receipt.Size != int64(len(reply)) || receipt.SHA256 != hashLine(reply) {
			failed[receipt.Batch-1] = true
		}
		if receipt.ModelID == "" || len(receipt.ModelID) > 256 || !validCheckString(receipt.ModelID) {
			failed[receipt.Batch-1] = true
		} else if model != "" && model != receipt.ModelID {
			return invalid()
		} else {
			model = receipt.ModelID
		}
		seen[receipt.Batch-1] = true
		result[receipt.Batch-1] = receipt
	}
	var failures []error
	for i, present := range seen {
		if !present || failed[i] {
			failures = append(failures, &AgentBatchError{Batch: i + 1, Err: errors.New("invalid agent receipts")})
		}
	}
	if len(failures) != 0 {
		return nil, "", errors.Join(failures...)
	}
	return result, model, nil
}
