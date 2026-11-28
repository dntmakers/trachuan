package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/ocrrequest"
)

const googleTermsID = "google-vision-2026-11-28"
const claudeTermsID = "claude-commercial-2026-11-28"

type Client struct {
	terms       map[string]registry.OCRTerms
	profiles    func() (map[string]Profile, error)
	credentials func() ([]byte, error)
	now         func() time.Time
	http        *http.Client
	apiKey      string
	token       func(context.Context, []byte) (string, error)
}

func NewClient(terms map[string]registry.OCRTerms) (*Client, error) {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		return nil, errors.New("ANTHROPIC_API_KEY is required")
	}
	transport := &http.Transport{Proxy: nil, ForceAttemptHTTP2: true}
	return &Client{terms: terms, profiles: LoadProfiles, credentials: func() ([]byte, error) { return os.ReadFile(os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")) }, now: time.Now, http: ocrrequest.DirectHTTPClient(&http.Client{Transport: transport, Timeout: 10 * time.Minute}), apiKey: key, token: googleToken}, nil
}

func (c *Client) checkLocal() (map[string]Profile, error) {
	if err := registry.ValidateOCRTerms(c.terms); err != nil {
		return nil, err
	}
	now := c.now().UTC()
	for _, id := range []string{googleTermsID, claudeTermsID} {
		terms, ok := c.terms[id]
		if !ok {
			return nil, errors.New("missing OCR terms")
		}
		approved, e1 := time.Parse("2006-01-02", terms.ApprovedOn)
		expiry, e2 := time.Parse("2006-01-02", terms.ReviewUntil)
		if e1 != nil || e2 != nil || now.Before(approved) || !now.Before(expiry.AddDate(0, 0, 1)) {
			return nil, errors.New("OCR terms outside approval period")
		}
	}
	profiles, err := c.profiles()
	if err != nil {
		return nil, err
	}
	creds, err := c.credentials()
	if err != nil {
		return nil, errors.New("cannot read Google credentials")
	}
	if err := profiles["google-vision-trachuan"].MatchGoogle(creds); err != nil {
		return nil, err
	}
	return profiles, nil
}

func (c *Client) Preflight(ctx context.Context) error {
	_, err := c.preflight(ctx)
	return err
}

func (c *Client) preflight(ctx context.Context) (Profile, error) {
	profiles, err := c.checkLocal()
	if err != nil {
		return Profile{}, err
	}
	payload, err := json.Marshal(map[string]any{"model": "claude-opus-5-5", "messages": []any{map[string]any{"role": "user", "content": Instruction}}})
	if err != nil {
		return Profile{}, errors.New("cannot encode identity preflight")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.anthropic.com/v1/messages/count_tokens", bytes.NewReader(payload))
	if err != nil {
		return Profile{}, errors.New("cannot create identity preflight")
	}
	req.GetBody = nil
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("Content-Type", "application/json")
	latest, err := c.checkLocal()
	if err != nil {
		return Profile{}, err
	}
	if latest["google-vision-trachuan"] != profiles["google-vision-trachuan"] || latest["claude-commercial-standard"] != profiles["claude-commercial-standard"] {
		return Profile{}, errors.New("OCR profiles changed before preflight")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return Profile{}, errors.New("identity preflight failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Profile{}, errors.New("identity preflight refused")
	}
	profile := profiles["claude-commercial-standard"]
	if err := profile.MatchClaude(resp.Header); err != nil {
		return Profile{}, err
	}
	if _, err := io.Copy(io.Discard, io.LimitReader(resp.Body, 65537)); err != nil {
		return Profile{}, errors.New("identity preflight failed")
	}
	return profile, nil
}
