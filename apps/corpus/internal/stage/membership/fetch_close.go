package membership

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

type FetchCloseItem struct {
	Key    string  `json:"key"`
	State  string  `json:"state"`
	SHA256 *string `json:"artifact_sha256"`
}

func FetchCloseInputHash(expandedHash string, items []FetchCloseItem) (string, error) {
	data, err := json.Marshal(struct {
		ExpandedHash string           `json:"expanded_hash"`
		Items        []FetchCloseItem `json:"items"`
	}{expandedHash, items})
	if err != nil {
		return "", fmt.Errorf("encode fetch close input: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
