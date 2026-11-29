package ocr

import (
	"encoding/base64"
	"encoding/json"
	"errors"
)

type openaiRecipe struct {
	checkerRecipe
	ImageDetail             string `json:"image_detail"`
	MaxInputTokens          int    `json:"max_input_tokens"`
	MaxWireBytes            int    `json:"max_wire_bytes"`
	ServiceTier             string `json:"service_tier"`
	PriceVersion            string `json:"price_version"`
	CountEnabled            bool   `json:"count_enabled"`
	ImageTokensMax          int    `json:"image_tokens_max"`
	ImageHeadroomPercent    int    `json:"image_headroom_percent"`
	InputFramingMinTokens   int    `json:"input_framing_min_tokens"`
	InputFramingMultiplier  int    `json:"input_framing_multiplier"`
	VisionTextBytesPerToken int    `json:"vision_text_bytes_per_token"`
}

func currentOpenAIRecipe() openaiRecipe {
	instructionHash, schemaHash := RecipeDigests()
	return openaiRecipe{checkerRecipe: checkerRecipe{SchemaVersion: 2, ID: "gpt-6-astra/high/framework-ocr-check-2", Endpoint: "https://api.openai.com/v1/responses", CountEndpoint: "https://api.openai.com/v1/responses/input_tokens", RequestMode: "direct-inline-page-pairs", Model: "gpt-6-astra", Effort: "high", Thinking: "reasoning-effort", ContextTokens: 1050000, MaxOutputTokens: 32000, RequestVersion: 2, InstructionVersion: InstructionVersion, InstructionSHA256: instructionHash, SchemaVersionID: SchemaVersion, SchemaSHA256: schemaHash, ResultVersion: 1, ValidatorVersion: 1}, ImageDetail: "high", MaxInputTokens: 244800, MaxWireBytes: 100000000, ServiceTier: "default", PriceVersion: "openai-standard-2026-11-29", ImageTokensMax: 3001, ImageHeadroomPercent: 1, InputFramingMinTokens: 16384, InputFramingMultiplier: 4, VisionTextBytesPerToken: 2}
}

func encodeOpenAICheckerRecipe() ([]byte, string, error) {
	if err := validateCurrentRecipe(); err != nil {
		return nil, "", err
	}
	data, err := json.Marshal(currentOpenAIRecipe())
	if err != nil {
		return nil, "", err
	}
	return data, hashLine(data), nil
}

type openaiContent struct {
	Type     string  `json:"type"`
	ImageURL string  `json:"image_url,omitempty"`
	Detail   string  `json:"detail,omitempty"`
	Text     *string `json:"text,omitempty"`
}

type openaiMessage struct {
	Role    string          `json:"role"`
	Content []openaiContent `json:"content"`
}

func openaiBody(pages []Page) ([]byte, error) {
	return openaiBodyWithRecipe(pages, currentOpenAIRecipe())
}

func openaiBodyWithRecipe(pages []Page, recipe openaiRecipe) ([]byte, error) {
	if _, err := pageSetHash(pages); err != nil {
		return nil, err
	}
	if err := validateCurrentRecipe(); err != nil {
		return nil, err
	}
	if len(pages) == 0 || len(pages) > maxPages {
		return nil, errors.New("invalid page count")
	}
	content := make([]openaiContent, 0, len(pages)*2)
	estimate := 0
	for _, p := range pages {
		if len(p.Image) == 0 || len(p.Image) > maxPageBytes || !validPageText(p.Text) {
			return nil, errors.New("invalid OCR page")
		}
		estimate += base64.StdEncoding.EncodedLen(len(p.Image)) + len(p.Text)
		if estimate > recipe.MaxWireBytes {
			return nil, errors.New("checker request exceeds limit")
		}
		content = append(content, openaiContent{Type: "input_image", ImageURL: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(p.Image), Detail: recipe.ImageDetail}, openaiContent{Type: "input_text", Text: &p.Text})
	}
	instruction := Instruction
	body := struct {
		Model              string          `json:"model"`
		Input              []openaiMessage `json:"input"`
		Text               any             `json:"text"`
		Reasoning          any             `json:"reasoning"`
		MaxOutputTokens    int             `json:"max_output_tokens"`
		Store              bool            `json:"store"`
		Truncation         string          `json:"truncation"`
		ServiceTier        string          `json:"service_tier"`
		PromptCacheOptions any             `json:"prompt_cache_options"`
	}{Model: recipe.Model, Input: []openaiMessage{{Role: "developer", Content: []openaiContent{{Type: "input_text", Text: &instruction}}}, {Role: "user", Content: content}}, Text: struct {
		Format any `json:"format"`
	}{Format: struct {
		Type   string          `json:"type"`
		Name   string          `json:"name"`
		Strict bool            `json:"strict"`
		Schema json.RawMessage `json:"schema"`
	}{"json_schema", "framework_ocr_check", true, json.RawMessage(Schema)}}, Reasoning: struct {
		Effort string `json:"effort"`
	}{recipe.Effort}, MaxOutputTokens: recipe.MaxOutputTokens, Truncation: "disabled", ServiceTier: recipe.ServiceTier, PromptCacheOptions: struct {
		Mode string `json:"mode"`
		TTL  string `json:"ttl"`
	}{"explicit", "30m"}}
	data, err := json.Marshal(body)
	if err != nil || len(data) > recipe.MaxWireBytes {
		return nil, errors.New("cannot encode checker request")
	}
	return data, nil
}
