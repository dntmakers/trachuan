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
	tree, err := parseProviderJSON(data, checkerProvider)
	if err != nil {
		return err
	}
	return validateMessagePagesFromProvider(tree)
}

func validateMessagePagesFromProvider(tree *providerValue) error {
	text, err := checkerEnvelopeText(tree)
	if err != nil {
		return err
	}
	return validateResultPages([]byte(text))
}
