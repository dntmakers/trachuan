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
	if len(replies) == 0 || len(replies) > 63 || len(raw) > 63*2048 || len(raw) == 0 || raw[len(raw)-1] != '\n' || !start.Before(end) {
		return invalid()
	}
	lines := bytes.Split(raw[:len(raw)-1], []byte{'\n'})
	if len(lines) != len(replies) {
		return invalid()
	}
	result := make([]agentReceipt, len(replies))
	seen := make([]bool, len(replies))
	model := ""
	for _, line := range lines {
		var receipt agentReceipt
		if !validBundleJSON(line) || json.Unmarshal(line, &receipt) != nil {
			return invalid()
		}
		canonical, err := json.Marshal(receipt)
		if err != nil || !bytes.Equal(canonical, line) || receipt.Batch < 1 || receipt.Batch > len(replies) || seen[receipt.Batch-1] || receipt.ModelID == "" || len(receipt.ModelID) > 256 || !validCheckString(receipt.ModelID) {
			return invalid()
		}
		reply := replies[receipt.Batch-1]
		dispatched, err := utcTime(receipt.DispatchedAt)
		if err != nil || dispatched.Before(start) || !dispatched.Before(end) || len(reply) == 0 || len(reply) > 262144 || receipt.Size != int64(len(reply)) || receipt.SHA256 != hashLine(reply) {
			return invalid()
		}
		if model != "" && model != receipt.ModelID {
			return invalid()
		}
		model = receipt.ModelID
		seen[receipt.Batch-1] = true
		result[receipt.Batch-1] = receipt
	}
	return result, model, nil
}
