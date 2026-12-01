package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
)

type checkerRecipe struct {
	SchemaVersion      int    `json:"schema_version"`
	ID                 string `json:"id"`
	Endpoint           string `json:"endpoint"`
	CountEndpoint      string `json:"count_endpoint"`
	APIVersion         string `json:"api_version"`
	RequestMode        string `json:"request_mode"`
	Model              string `json:"model"`
	Effort             string `json:"effort"`
	Thinking           string `json:"thinking"`
	ContextTokens      int    `json:"context_tokens"`
	MaxOutputTokens    int    `json:"max_output_tokens"`
	RequestVersion     int    `json:"request_version"`
	InstructionVersion string `json:"instruction_version"`
	InstructionSHA256  string `json:"instruction_sha256"`
	SchemaVersionID    string `json:"schema_version_id"`
	SchemaSHA256       string `json:"schema_sha256"`
	ResultVersion      int    `json:"result_version"`
	ValidatorVersion   int    `json:"validator_version"`
}

func encodeCheckerRecipe() ([]byte, string, error) {
	instructionHash, schemaHash := RecipeDigests()
	if err := validateCurrentRecipe(); err != nil {
		return nil, "", err
	}
	recipe := checkerRecipe{
		SchemaVersion: 1, ID: "claude-opus-5-5/high/framework-ocr-check-1",
		Endpoint: "https://api.anthropic.com/v1/messages", CountEndpoint: "https://api.anthropic.com/v1/messages/count_tokens",
		APIVersion: "2023-06-01", RequestMode: "direct-inline-page-pairs", Model: "claude-opus-5-5",
		Effort: "high", Thinking: "adaptive", ContextTokens: 1000000, MaxOutputTokens: 32000,
		RequestVersion: 1, InstructionVersion: InstructionVersion, InstructionSHA256: instructionHash,
		SchemaVersionID: SchemaVersion, SchemaSHA256: schemaHash, ResultVersion: 1, ValidatorVersion: 1,
	}
	data, err := json.Marshal(recipe)
	if err != nil {
		return nil, "", err
	}
	return data, hashLine(data), nil
}

func decodeCheckerRecipe(data []byte) (checkerRecipe, error) {
	var recipe checkerRecipe
	canonical, _, err := encodeCheckerRecipe()
	if err != nil {
		return recipe, errors.New("invalid checker recipe")
	}
	if !bytes.Equal(data, canonical) {
		openai, _, openaiErr := encodeOpenAICheckerRecipe()
		if openaiErr != nil || !bytes.Equal(data, openai) {
			agent, _, agentErr := encodeAgentCheckerRecipe()
			if agentErr != nil || !bytes.Equal(data, agent) {
				corrected, _, correctedErr := encodeCorrectedCheckRecipe()
				if correctedErr != nil || !bytes.Equal(data, corrected) {
					return recipe, errors.New("invalid checker recipe")
				}
			}
		}
	}
	if json.Unmarshal(data, &recipe) != nil {
		return recipe, errors.New("invalid checker recipe")
	}
	return recipe, nil
}
