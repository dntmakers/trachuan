package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

type ClaudeUsage struct {
	Input         int64
	Output        int64
	CacheRead     int64
	CacheCreation int64
	Final         bool
}

func parseClaudeUsage(data []byte) (ClaudeUsage, error) {
	raw, err := extractUsage(data)
	if err != nil {
		return ClaudeUsage{}, err
	}
	var fields struct {
		Input         *int64 `json:"input_tokens"`
		Output        *int64 `json:"output_tokens"`
		CacheRead     *int64 `json:"cache_read_input_tokens"`
		CacheCreation *int64 `json:"cache_creation_input_tokens"`
	}
	if decodeProviderJSON(raw, &fields) != nil || fields.Input == nil || fields.Output == nil {
		return ClaudeUsage{}, errors.New("missing checker usage")
	}
	u := ClaudeUsage{Input: *fields.Input, Output: *fields.Output, Final: true}
	if fields.CacheRead != nil {
		u.CacheRead = *fields.CacheRead
	}
	if fields.CacheCreation != nil {
		u.CacheCreation = *fields.CacheCreation
	}
	if u.Input < 0 || u.Output < 0 || u.CacheRead < 0 || u.CacheCreation < 0 {
		return ClaudeUsage{}, errors.New("invalid checker usage")
	}
	return u, nil
}

func extractUsage(data []byte) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return nil, errors.New("invalid checker usage envelope")
	}
	var usage json.RawMessage
	for dec.More() {
		token, err = dec.Token()
		if err != nil {
			return nil, errors.New("invalid checker usage envelope")
		}
		name, ok := token.(string)
		if !ok {
			return nil, errors.New("invalid checker usage envelope")
		}
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return nil, errors.New("invalid checker usage envelope")
		}
		if strings.EqualFold(name, "usage") {
			if name != "usage" || usage != nil {
				return nil, errors.New("invalid checker usage key")
			}
			usage = value
		}
	}
	token, err = dec.Token()
	if err != nil || token != json.Delim('}') {
		return nil, errors.New("invalid checker usage envelope")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF || usage == nil {
		return nil, errors.New("missing checker usage")
	}
	return usage, nil
}
