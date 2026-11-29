package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

type oauthAuditTransport struct {
	base  http.RoundTripper
	clock func() time.Time
}

func (t oauthAuditTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || req.URL.String() != "https://oauth2.googleapis.com/token" || req.Body == nil || t.base == nil || t.clock == nil {
		return nil, errors.New("invalid OAuth request")
	}
	req.GetBody = nil
	if err := recordSend(req.Context(), "oauth", "", "", t.clock(), true); err != nil {
		return nil, err
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp, err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	_ = resp.Body.Close()
	var token struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if readErr != nil || len(body) > 1<<20 || json.Unmarshal(body, &token) != nil || token.AccessToken == "" || !strings.EqualFold(token.TokenType, "Bearer") || token.ExpiresIn <= 0 {
		return nil, errors.New("invalid OAuth token response")
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

type oauthContextTransport struct {
	ctx  context.Context
	base http.RoundTripper
}

func (t oauthContextTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.base.RoundTrip(req.Clone(t.ctx))
}
