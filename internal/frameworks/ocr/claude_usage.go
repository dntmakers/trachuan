package ocr

import (
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type ClaudeUsage struct {
	Input         int64
	Output        int64
	CacheRead     int64
	CacheCreation int64
	Final         bool
}

func parseClaudeUsage(data []byte) (ClaudeUsage, error) {
	var envelope struct {
		Usage *struct {
			Input         *int64 `json:"input_tokens"`
			Output        *int64 `json:"output_tokens"`
			CacheRead     *int64 `json:"cache_read_input_tokens"`
			CacheCreation *int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	if _, err := steprecipe.CanonicalJSON(data); err != nil {
		return ClaudeUsage{}, errors.New("invalid checker usage")
	}
	if json.Unmarshal(data, &envelope) != nil || envelope.Usage == nil || envelope.Usage.Input == nil || envelope.Usage.Output == nil {
		return ClaudeUsage{}, errors.New("missing checker usage")
	}
	u := ClaudeUsage{Input: *envelope.Usage.Input, Output: *envelope.Usage.Output, Final: true}
	if envelope.Usage.CacheRead != nil {
		u.CacheRead = *envelope.Usage.CacheRead
	}
	if envelope.Usage.CacheCreation != nil {
		u.CacheCreation = *envelope.Usage.CacheCreation
	}
	if u.Input < 0 || u.Output < 0 || u.CacheRead < 0 || u.CacheCreation < 0 {
		return ClaudeUsage{}, errors.New("invalid checker usage")
	}
	return u, nil
}
