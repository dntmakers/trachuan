package ocr

import (
	"encoding/json"
	"errors"
	"math/big"
)

type openAIActivation struct {
	SchemaVersion           int    `json:"schema_version"`
	RecipeSHA256            string `json:"recipe_sha256"`
	AccountProfile          string `json:"account_profile"`
	IdentitySHA256          string `json:"identity_sha256"`
	PageCount               int64  `json:"page_count"`
	FramingRequestSHA256    string `json:"framing_request_sha256"`
	FramingInputTokens      int64  `json:"framing_input_tokens"`
	TextAddedBytes          int64  `json:"text_added_bytes"`
	TextBaselineInputTokens int64  `json:"text_baseline_input_tokens"`
	TextSampleInputTokens   int64  `json:"text_sample_input_tokens"`
}

func openAIPinnedAdmission(a openAIActivation, pages, vision int64) (int64, int64, error) {
	_, recipe, err := encodeOpenAICheckerRecipe()
	if err != nil {
		return 0, 0, err
	}
	return openAIAdmission(a, recipe, pages, vision, int64(len(Instruction)), int64(len(Schema)))
}

func openAIAdmissionWithRecipe(a openAIActivation, r openaiRecipe, recipe string, pages, vision, instruction, schema int64) (int64, int64, error) {
	invalid := func() (int64, int64, error) { return 0, 0, errors.New("invalid OpenAI admission") }
	data, err := json.Marshal(r)
	_, _, activationErr := encodeOpenAIActivation(a)
	if err != nil || activationErr != nil || hashLine(data) != recipe || a.RecipeSHA256 != recipe || pages < 1 || pages > maxPages || a.PageCount != pages || vision < 0 || vision > pages*maxPageTextBytes || instruction < 1 || schema < 1 || r.MaxInputTokens < 1 || r.MaxOutputTokens < 1 || r.ImageTokensMax < 1 || r.ImageHeadroomPercent < 0 || r.InputFramingMinTokens < 1 || r.InputFramingMultiplier < 1 || r.VisionTextBytesPerToken < 1 {
		return invalid()
	}
	image := new(big.Int).Mul(big.NewInt(int64(r.ImageTokensMax)), new(big.Int).Add(big.NewInt(100), big.NewInt(int64(r.ImageHeadroomPercent))))
	image.Add(image, big.NewInt(99)).Quo(image, big.NewInt(100)).Mul(image, big.NewInt(pages))
	framing := new(big.Int).Mul(big.NewInt(a.FramingInputTokens), big.NewInt(int64(r.InputFramingMultiplier)))
	if framing.Cmp(big.NewInt(int64(r.InputFramingMinTokens))) < 0 {
		framing.SetInt64(int64(r.InputFramingMinTokens))
	}
	divisor := int64(r.VisionTextBytesPerToken)
	text := vision / divisor
	if vision%divisor != 0 {
		text++
	}
	bound := image.Add(image, framing)
	bound.Add(bound, big.NewInt(instruction)).Add(bound, big.NewInt(schema)).Add(bound, big.NewInt(text))
	if !bound.IsInt64() || bound.Int64() > int64(r.MaxInputTokens) {
		return invalid()
	}
	reserve := new(big.Int).Mul(bound, big.NewInt(10))
	reserve.Add(reserve, new(big.Int).Mul(big.NewInt(50), big.NewInt(int64(r.MaxOutputTokens))))
	if !reserve.IsInt64() {
		return invalid()
	}
	return bound.Int64(), reserve.Int64(), nil
}

func openAIAdmission(a openAIActivation, recipe string, pages, vision, instruction, schema int64) (int64, int64, error) {
	_, pinned, err := encodeOpenAICheckerRecipe()
	if err != nil || recipe != pinned {
		return 0, 0, errors.New("invalid OpenAI recipe")
	}
	return openAIAdmissionWithRecipe(a, currentOpenAIRecipe(), recipe, pages, vision, instruction, schema)
}
