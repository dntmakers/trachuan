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
	if _, err := pageSetHash(pages); err != nil {
		return nil, err
	}
	if err := validateCurrentRecipe(); err != nil {
		return nil, err
	}
	if len(pages) == 0 || len(pages) > maxPages {
		return nil, errors.New("invalid page count")
	}
	estimate := 0
	for _, p := range pages {
		if len(p.Image) == 0 || len(p.Image) > maxPageBytes || !validPageText(p.Text) {
			return nil, errors.New("invalid OCR page")
		}
		estimate += base64.StdEncoding.EncodedLen(len(p.Image)) + len(p.Text)
		if estimate > maxCheckerWireBytes {
			return nil, errors.New("checker request exceeds limit")
		}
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
	if decodeErr := json.Unmarshal(encoded, &body); decodeErr != nil {
		return nil, errors.New("cannot encode checker request")
	}
	body["system"] = Instruction
	body["thinking"] = map[string]any{"type": "adaptive"}
	if !check {
		delete(body, "max_tokens")
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, errors.New("cannot encode checker request")
	}
	if err := checkWireSize("claude", len(data)); err != nil {
		return nil, err
	}
	return data, nil
}

func (c *Client) claudeRequest(ctx context.Context, pages []Page, check bool) ([]byte, ClaudeUsage, error) {
	if _, err := pageSetHash(pages); err != nil {
		return nil, ClaudeUsage{}, err
	}
	snapshot := clonePages(pages)
	if err := c.checkCheckerInput(ctx, snapshot); err != nil {
		return nil, ClaudeUsage{}, err
	}
	body, err := claudeBody(snapshot, check)
	if err != nil {
		return nil, ClaudeUsage{}, err
	}
	key := c.claudeKey()
	matched, err := c.preflightWithKey(ctx, key)
	if err != nil {
		return nil, ClaudeUsage{}, err
	}
	path := "/v1/messages/count_tokens"
	if check {
		path = "/v1/messages"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.anthropic.com"+path, bytes.NewReader(body))
	if err != nil {
		return nil, ClaudeUsage{}, errors.New("cannot create Claude request")
	}
	req.GetBody = nil
	req.Header.Set("x-api-key", key)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("content-type", "application/json")
	operation := "count"
	if check {
		operation = "checker"
	}
	resp, err := c.send(req, matched, operation)
	if err != nil {
		return nil, ClaudeUsage{}, errors.New("checker request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if !check {
		if matchErr := matched.claude.MatchClaude(resp.Header); matchErr != nil {
			return nil, ClaudeUsage{}, matchErr
		}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024+1))
	if err != nil || len(data) > 16*1024*1024 || (resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength) {
		return nil, ClaudeUsage{}, errors.New("invalid Claude response")
	}
	if resp.StatusCode != http.StatusOK {
		if check {
			return nil, ClaudeUsage{}, errCheckerProviderRefusal
		}
		return nil, ClaudeUsage{}, errors.New("checker request refused")
	}
	if check {
		if matchErr := matched.claude.MatchClaude(resp.Header); matchErr != nil {
			return nil, ClaudeUsage{}, matchErr
		}
	}
	kind := countProvider
	if check {
		kind = checkerProvider
	}
	tree, err := parseProviderJSON(data, kind)
	if err != nil {
		return nil, ClaudeUsage{}, err
	}
	if check {
		usage, usageErr := usageFromProvider(tree)
		if usageErr != nil {
			return nil, ClaudeUsage{}, usageErr
		}
		if resultErr := validateMessagePagesFromProvider(tree); resultErr != nil {
			return nil, usage, resultErr
		}
		return data, usage, nil
	}
	return data, ClaudeUsage{tree: tree}, nil
}

func (c *Client) CountTokens(ctx context.Context, pages []Page) (int64, error) {
	_, usage, err := c.claudeRequest(ctx, pages, false)
	if err != nil {
		return 0, err
	}
	return tokenCountFromProvider(usage.tree)
}
