package ocr

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"

	"danny.vn/trachuan/internal/ocrrequest"
)

func (c *Client) Recognize(ctx context.Context, image []byte) (string, error) {
	if err := c.validTerms(googleTermsID); err != nil {
		return "", err
	}
	if err := c.checkScope(ctx); err != nil {
		return "", err
	}
	if len(image) == 0 || len(image) > maxPageBytes {
		return "", errors.New("invalid page image")
	}
	body, err := ocrrequest.VisionBody(image)
	if err != nil {
		return "", errors.New("cannot encode Vision request")
	}
	bodyDigest, err := validateVisionRequest(body)
	if err != nil {
		return "", err
	}
	if matchErr := c.checkVisionInput(ctx, bodyDigest); matchErr != nil {
		return "", matchErr
	}
	matched, err := c.checkLocalFor(false)
	if err != nil {
		return "", err
	}
	token, err := c.token(ctx, matched.credentials)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://vision.googleapis.com/v1/images:annotate", bytes.NewReader(body))
	if err != nil {
		return "", errors.New("cannot create Vision request")
	}
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("x-goog-user-project", matched.google.ProjectID)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.send(req, matched, "vision")
	if err != nil {
		return "", errors.New("vision request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 50_000_001))
	if err != nil || len(data) > 50_000_000 {
		return "", errors.New("incomplete Vision response")
	}
	if resp.StatusCode != http.StatusOK {
		return "", visionFailure{kind: "provider_error"}
	}
	tree, err := parseProviderJSON(data, visionProvider)
	if err != nil || !tree.valid {
		return "", visionFailure{kind: "invalid_result"}
	}
	found, err := visionHasProviderError(tree)
	if err != nil {
		return "", visionFailure{kind: "invalid_result"}
	}
	if found {
		return "", visionFailure{kind: "provider_error"}
	}
	text, err := visionText(tree)
	if err != nil {
		return "", visionFailure{kind: "invalid_result"}
	}
	return text, nil
}
