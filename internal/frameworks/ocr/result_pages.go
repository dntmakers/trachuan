package ocr

import (
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func validateResultPages(data []byte) error {
	if _, err := steprecipe.CanonicalJSON(data); err != nil {
		return errors.New("invalid checker result")
	}
	var result struct {
		Coverage []struct {
			Page int `json:"page"`
		} `json:"coverage"`
		Findings []struct {
			Page int `json:"page"`
		} `json:"findings"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Coverage) == 0 || result.Findings == nil {
		return errors.New("invalid checker page data")
	}
	for _, page := range result.Coverage {
		if page.Page <= 0 {
			return errors.New("invalid checker page")
		}
	}
	for _, item := range result.Findings {
		if item.Page <= 0 {
			return errors.New("invalid checker page")
		}
	}
	return nil
}

func validateMessagePages(data []byte) error {
	if _, err := steprecipe.CanonicalJSON(data); err != nil {
		return errors.New("invalid checker response")
	}
	var message struct {
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if decodeProviderJSON(data, &message) != nil || message.StopReason != "end_turn" {
		return errors.New("invalid checker response")
	}
	text := ""
	for _, block := range message.Content {
		switch block.Type {
		case "thinking", "redacted_thinking":
		case "text":
			if text != "" || block.Text == "" {
				return errors.New("invalid checker response")
			}
			text = block.Text
		default:
			return errors.New("invalid checker response")
		}
	}
	return validateResultPages([]byte(text))
}
