package ocr

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"path/filepath"

	"golang.org/x/sys/unix"
)

//go:embed testdata/activation-vi-sample.txt
var activationSample string

//go:embed testdata/activation-vi-smallprint.txt
var activationSmallText string

//go:embed testdata/activation-vi-smallprint.jpg
var activationSmallImage []byte

type OpenAIActivationResult struct {
	SHA256                  string
	Model                   string
	Detail                  string
	Width                   int
	Height                  int
	ImageTokenDelta         int64
	FramingInputTokens      int64
	TextAddedBytes          int64
	TextBaselineInputTokens int64
	TextSampleInputTokens   int64
}

func (c *Client) activateOpenAI(ctx context.Context, l *ledger, pageCount int, key string) (OpenAIActivationResult, error) {
	fail := func() (OpenAIActivationResult, error) {
		return OpenAIActivationResult{}, errors.New("OpenAI activation failed")
	}
	if ctx == nil || l == nil || l.lock == nil || l.failed || key == "" || pageCount < 1 || pageCount > maxPages || c == nil || c.http == nil || c.now == nil || (c.profiles == nil && c.profileMode == nil) || c.credentials == nil {
		return fail()
	}
	root := l.work
	if err := canonicalDirectory(root); err != nil {
		return fail()
	}
	if err := checkOCRDirectory(filepath.Join(root, "ocr")); err != nil {
		return fail()
	}
	destination, err := (&ledgerSequence{}).ensureChildDirectory(filepath.Join(root, "ocr"), "activation")
	if err != nil {
		return fail()
	}
	if err = checkOCRDirectory(destination); err != nil {
		return fail()
	}
	if err = unix.Access(destination, unix.W_OK); err != nil {
		return fail()
	}
	_, recipeHash, err := encodeOpenAICheckerRecipe()
	if err != nil {
		return fail()
	}
	a := openAIActivation{1, recipeHash, "openai-frameworks-standard", hashLine([]byte("activation identity")), int64(pageCount), hashLine([]byte("activation")), 1, 2, 1, 2}
	if _, _, err = openAIPinnedAdmission(a, int64(pageCount), 0); err != nil {
		return fail()
	}
	client := *c
	client.requireAudit = false
	ctx = context.WithValue(ctx, ledgerScopeKey{}, nil)
	snapshot, err := client.checkLocal()
	if err != nil || snapshot.openai.OrganizationID == "" || snapshot.openai.ProjectID == "" || snapshot.openai.ProjectID == "trachuan-activation-invalid-project" {
		return fail()
	}
	if err = client.openaiPreflightSnapshot(ctx, key, snapshot); err != nil {
		return fail()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.openai.com/v1/models/gpt-6-astra", nil)
	if err != nil {
		return fail()
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("OpenAI-Organization", snapshot.openai.OrganizationID)
	req.Header.Set("OpenAI-Project", "trachuan-activation-invalid-project")
	resp, err := client.send(req, snapshot, "openai_preflight")
	if err != nil {
		return fail()
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 401 && resp.StatusCode != 403 && resp.StatusCode != 404 {
		return fail()
	}
	var tiny bytes.Buffer
	if err = jpeg.Encode(&tiny, image.NewRGBA(image.Rect(0, 0, 1, 1)), nil); err != nil {
		return fail()
	}
	small := Page{Image: tiny.Bytes(), Text: "x"}
	large := Page{Image: activationSmallImage, Text: "x"}
	baseline, _, err := client.activationRequest(ctx, snapshot, key, []Page{small}, true)
	if err != nil {
		return fail()
	}
	imageUsage, _, err := client.activationRequest(ctx, snapshot, key, []Page{large}, true)
	if err != nil {
		return fail()
	}
	delta := imageUsage.Input - baseline.Input
	recipe := currentOpenAIRecipe()
	allowance := (int64(recipe.ImageTokensMax)*int64(100+recipe.ImageHeadroomPercent) + 99) / 100
	if delta <= 0 || delta > allowance {
		return fail()
	}
	pages := make([]Page, pageCount)
	for i := range pages {
		pages[i] = small
	}
	framing, body, err := client.activationRequest(ctx, snapshot, key, pages, true)
	if err != nil || framing.TTL30mTokens != 0 || framing.TTL12hTokens != 0 {
		return fail()
	}
	textBase, _, err := client.activationRequest(ctx, snapshot, key, pages, true)
	if err != nil {
		return fail()
	}
	runes := []rune(activationSample)
	added := 0
	for i := range pages {
		start := len(runes) * i / pageCount
		end := len(runes) * (i + 1) / pageCount
		pages[i].Text += string(runes[start:end])
		added += len(pages[i].Text) - len(small.Text)
	}
	textSample, _, err := client.activationRequest(ctx, snapshot, key, pages, true)
	if err != nil || textSample.Input <= textBase.Input || int64(added)/2 < textSample.Input-textBase.Input {
		return fail()
	}
	checkPages := []Page{{Image: activationSmallImage, Text: activationSmallText}}
	_, checkBody, err := client.activationRequest(ctx, snapshot, key, checkPages, false)
	if err != nil {
		return fail()
	}
	check, _, err := parseOpenAIResponse(checkBody, checkPages)
	if err != nil || check.WrongDocument || check.Verdict != "clean" || len(check.Findings) != 0 || check.DroppedEqual != 0 {
		return fail()
	}
	a = openAIActivation{1, recipeHash, "openai-frameworks-standard", openAIIdentityHash(snapshot), int64(pageCount), hashLine(body), framing.Input, int64(added), textBase.Input, textSample.Input}
	if _, _, err = openAIPinnedAdmission(a, int64(pageCount), 0); err != nil {
		return fail()
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(activationSmallImage))
	if err != nil {
		return fail()
	}
	digest, err := writeOpenAIActivation(root, a)
	if err != nil {
		return fail()
	}
	return OpenAIActivationResult{SHA256: digest, Model: recipe.Model, Detail: recipe.ImageDetail, Width: config.Width, Height: config.Height, ImageTokenDelta: delta, FramingInputTokens: framing.Input, TextAddedBytes: int64(added), TextBaselineInputTokens: textBase.Input, TextSampleInputTokens: textSample.Input}, nil
}

func (c *Client) activationRequest(ctx context.Context, snapshot identitySnapshot, key string, pages []Page, measurement bool) (OpenAIUsage, []byte, error) {
	fail := func() (OpenAIUsage, []byte, error) {
		return OpenAIUsage{}, nil, errors.New("OpenAI activation request failed")
	}
	recipe := currentOpenAIRecipe()
	if measurement {
		recipe.MaxOutputTokens = 16
	}
	body, err := openaiBodyWithRecipe(pages, recipe)
	if err != nil {
		return fail()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, recipe.Endpoint, bytes.NewReader(body))
	if err != nil {
		return fail()
	}
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("OpenAI-Organization", snapshot.openai.OrganizationID)
	req.Header.Set("OpenAI-Project", snapshot.openai.ProjectID)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.send(req, snapshot, "openai_checker")
	if err != nil {
		return fail()
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024+1))
	if err != nil || len(data) > 16*1024*1024 || (resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength) || resp.StatusCode != 200 {
		return fail()
	}
	tree, err := parseProviderJSON(data, checkerProvider)
	if err != nil || tree == nil || !tree.valid {
		return fail()
	}
	usage, err := openaiUsage(tree)
	if err != nil || usage.Model != recipe.Model || usage.ServiceTier != recipe.ServiceTier {
		return fail()
	}
	if measurement {
		status, e := openaiString(tree, "status")
		if e != nil || (status != "completed" && status != "incomplete") || usage.Output > 16 {
			return fail()
		}
		return usage, body, nil
	}
	return usage, data, nil
}
