package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"danny.vn/trachuan/internal/ocrrequest"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

func googleToken(ctx context.Context, creds []byte) (string, error) {
	var metadata struct {
		TokenURI string `json:"token_uri"`
	}
	if json.Unmarshal(creds, &metadata) != nil || metadata.TokenURI != "https://oauth2.googleapis.com/token" {
		return "", errors.New("invalid Google token endpoint")
	}
	cfg, err := google.JWTConfigFromJSON(creds, "https://www.googleapis.com/auth/cloud-vision")
	if err != nil {
		return "", errors.New("invalid Google credentials")
	}
	client := directClient(30 * time.Second)
	client.Transport = oauthAuditTransport{base: client.Transport, clock: time.Now}
	token, err := cfg.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, client)).Token()
	if err != nil || token == nil || !token.Valid() {
		return "", errors.New("vision authentication failed")
	}
	return token.AccessToken, nil
}

func (c *Client) Recognize(ctx context.Context, image []byte) (string, error) {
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
	matched, err := c.checkLocal()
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
	if validateVisionResponseJSON(data) != nil {
		return "", visionFailure{kind: "invalid_result"}
	}
	found, errorErr := visionHasProviderError(data)
	if errorErr != nil {
		return "", visionFailure{kind: "invalid_result"}
	}
	if found {
		return "", visionFailure{kind: "provider_error"}
	}
	var result struct {
		Responses []struct {
			FullTextAnnotation struct {
				Text string `json:"text"`
			} `json:"fullTextAnnotation"`
			Error *json.RawMessage `json:"error"`
		} `json:"responses"`
	}
	if decodeProviderJSON(data, &result) != nil || len(result.Responses) != 1 {
		return "", visionFailure{kind: "invalid_result"}
	}
	if result.Responses[0].Error != nil {
		return "", visionFailure{kind: "provider_error"}
	}
	return result.Responses[0].FullTextAnnotation.Text, nil
}
