package ocr

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"danny.vn/trachuan/internal/ocrrequest"
	"github.com/anthropics/anthropic-sdk-go/v2"
)

type Page struct {
	Image []byte
	Text  string
}

func claudeBody(pages []Page, check bool) ([]byte, error) {
	if len(pages) == 0 {
		return nil, errors.New("no pages")
	}
	content := []anthropic.ContentBlockParamUnion{}
	for _, p := range pages {
		if len(p.Image) == 0 {
			return nil, errors.New("empty page image")
		}
		content = append(content, anthropic.NewImageBlockBase64("image/jpeg", base64.StdEncoding.EncodeToString(p.Image)), anthropic.NewTextBlock(p.Text))
	}
	var schema map[string]any
	if json.Unmarshal([]byte(Schema), &schema) != nil {
		return nil, errors.New("invalid checker schema")
	}
	params := ocrrequest.ClaudeParams("claude-opus-5-5", "high", 32000, content, schema)
	encoded, err := json.Marshal(params)
	if err != nil {
		return nil, errors.New("cannot encode checker request")
	}
	var body map[string]any
	if err := json.Unmarshal(encoded, &body); err != nil {
		return nil, errors.New("cannot encode checker request")
	}
	body["system"] = Instruction
	body["thinking"] = map[string]any{"type": "adaptive"}
	if !check {
		delete(body, "max_tokens")
	}
	return json.Marshal(body)
}

func (c *Client) claudeRequest(ctx context.Context, pages []Page, check bool) ([]byte, error) {
	body, err := claudeBody(pages, check)
	if err != nil {
		return nil, err
	}
	matched, err := c.preflight(ctx)
	if err != nil {
		return nil, err
	}
	profiles, err := c.checkLocal()
	if err != nil {
		return nil, err
	}
	if matched != profiles["claude-commercial-standard"] {
		return nil, errors.New("checker profile changed during preflight")
	}
	path := "/v1/messages/count_tokens"
	if check {
		path = "/v1/messages"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.anthropic.com"+path, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("cannot create Claude request")
	}
	req.GetBody = nil
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("content-type", "application/json")
	latest, err := c.checkLocal()
	if err != nil {
		return nil, err
	}
	if matched != latest["claude-commercial-standard"] || profiles["google-vision-trachuan"] != latest["google-vision-trachuan"] {
		return nil, errors.New("OCR profile changed before send")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("checker request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("checker request refused")
	}
	if matchErr := profiles["claude-commercial-standard"].MatchClaude(resp.Header); matchErr != nil {
		return nil, matchErr
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024+1))
	if err != nil || len(data) > 16*1024*1024 {
		return nil, errors.New("invalid Claude response")
	}
	return data, nil
}

func (c *Client) CountTokens(ctx context.Context, pages []Page) (int64, error) {
	data, err := c.claudeRequest(ctx, pages, false)
	if err != nil {
		return 0, err
	}
	var result struct {
		InputTokens int64 `json:"input_tokens"`
	}
	if json.Unmarshal(data, &result) != nil || result.InputTokens <= 0 {
		return 0, errors.New("invalid Claude token count")
	}
	return result.InputTokens, nil
}
