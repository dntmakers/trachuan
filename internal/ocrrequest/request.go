package ocrrequest

import (
	"encoding/base64"
	"encoding/json"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

type visionPage struct {
	Image struct {
		Content string `json:"content"`
	} `json:"image"`
	Features     []visionFeature `json:"features"`
	ImageContext struct {
		LanguageHints []string `json:"languageHints"`
	} `json:"imageContext"`
}
type visionFeature struct {
	Type  string `json:"type"`
	Model string `json:"model"`
}

func VisionBody(image []byte) ([]byte, error) {
	page := visionPage{Features: []visionFeature{{Type: "DOCUMENT_TEXT_DETECTION", Model: "builtin/latest"}}}
	page.Image.Content = base64.StdEncoding.EncodeToString(image)
	page.ImageContext.LanguageHints = []string{"vi"}
	return json.Marshal(struct {
		Requests []visionPage `json:"requests"`
	}{[]visionPage{page}})
}

func ClaudeParams(model, effort string, maxTokens int64, content []anthropic.ContentBlockParamUnion, schema map[string]any) anthropic.MessageNewParams {
	return anthropic.MessageNewParams{Model: anthropic.Model(model), MaxTokens: maxTokens, Messages: []anthropic.MessageParam{anthropic.NewUserMessage(content...)}, OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffort(effort), Format: anthropic.JSONOutputFormatParam{Schema: schema}}}
}
