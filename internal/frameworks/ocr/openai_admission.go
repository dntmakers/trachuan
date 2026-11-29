package ocr

import "errors"

type openAIActivation struct {
	SchemaVersion           int    `json:"schema_version"`
	RecipeSHA256            string `json:"recipe_sha256"`
	AccountProfile          string `json:"account_profile"`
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

func openAIAdmission(a openAIActivation, recipe string, pages, vision, instruction, schema int64) (int64, int64, error) {
	invalid := func() (int64, int64, error) { return 0, 0, errors.New("invalid OpenAI admission") }
	_, pinned, err := encodeOpenAICheckerRecipe()
	_, _, activationErr := encodeOpenAIActivation(a)
	if err != nil || activationErr != nil || recipe != pinned || a.RecipeSHA256 != recipe || pages < 1 || pages > maxPages || a.PageCount != pages || vision < 0 || vision > pages*maxPageTextBytes || instruction < 1 || instruction > 244800 || schema < 1 || schema > 244800 || a.FramingInputTokens > 244800/4 {
		return invalid()
	}
	framing := a.FramingInputTokens * 4
	if framing < 16384 {
		framing = 16384
	}
	bound := pages*3032 + instruction + schema + vision/2 + vision%2 + framing
	if bound > 244800 {
		return invalid()
	}
	return bound, 10*bound + 50*int64(currentOpenAIRecipe().MaxOutputTokens), nil
}
