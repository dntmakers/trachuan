package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
)

type openAICheckEvidence struct {
	Version     int             `json:"version"`
	Attempt     string          `json:"attempt"`
	CheckKey    string          `json:"check_key"`
	InputDigest string          `json:"input_sha256"`
	Usage       *OpenAIUsage    `json:"usage,omitempty"`
	Failure     string          `json:"failure,omitempty"`
	Result      *validatedCheck `json:"result,omitempty"`
	Reason      string          `json:"reason,omitempty"`
}

func encodeOpenAIEvidence(evidence openAICheckEvidence, attempt ledgerRecord) ([]byte, error) {
	data, err := json.Marshal(evidence)
	if err != nil {
		return nil, err
	}
	if _, err = decodeOpenAIEvidence(data, attempt); err != nil {
		return nil, err
	}
	return data, nil
}

func decodeOpenAIEvidence(data []byte, attempt ledgerRecord) (openAICheckEvidence, error) {
	var evidence openAICheckEvidence
	invalid := func() (openAICheckEvidence, error) {
		return openAICheckEvidence{}, errors.New("invalid OpenAI evidence")
	}
	if len(data) > 16*1024*1024 {
		return invalid()
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&evidence) != nil {
		return invalid()
	}
	encoded, err := json.Marshal(evidence)
	if err != nil || !bytes.Equal(encoded, data) || attempt.Kind != "openai" || evidence.Version != 2 || evidence.Attempt != attempt.ID || evidence.CheckKey != attempt.CheckKey || evidence.InputDigest != attempt.InputDigest {
		return invalid()
	}
	if evidence.Usage == nil {
		if evidence.Failure != "unpriced_usage" || evidence.Result != nil || (evidence.Reason != "missing_usage" && evidence.Reason != "invalid_usage" && evidence.Reason != "unsupported_price") {
			return invalid()
		}
	} else {
		usage := *evidence.Usage
		usage.Final = true
		cost, ok := openAIPrice(usage)
		if !ok || evidence.Reason != "" || (evidence.Failure == "" && (evidence.Result == nil || !validOpenAIResultUsage("completed", usage, attempt.AdmittedInputTokens) || cost > attempt.Reserved)) || (evidence.Failure != "" && (evidence.Result != nil || (evidence.Failure != "invalid_result" && evidence.Failure != "checker_error"))) {
			return invalid()
		}
	}
	return evidence, nil
}

func readOpenAIEvidence(work string, attempt ledgerRecord) (openAICheckEvidence, string, error) {
	data, err := readOCRPrivateFile(filepath.Join(work, "ocr", "calls", attempt.ID+".json"), 16*1024*1024)
	if err != nil {
		return openAICheckEvidence{}, "", err
	}
	evidence, err := decodeOpenAIEvidence(data, attempt)
	if err != nil {
		return openAICheckEvidence{}, "", err
	}
	return evidence, hashLine(data), nil
}
