package ocr

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

const googleTermsID = "google-vision-2026-11-28"
const claudeTermsID = "claude-commercial-2026-11-28"

type Client struct {
	terms        map[string]registry.OCRTerms
	profiles     func() (map[string]Profile, error)
	profileMode  func(bool) (map[string]Profile, error)
	credentials  func() ([]byte, error)
	now          func() time.Time
	http         *http.Client
	apiKey       string
	token        func(context.Context, []byte) (string, error)
	requireAudit bool
	capRegistry  *registry.Registry
}
type identitySnapshot struct {
	google, claude, openai Profile
	credentials            []byte
	credentialsDigest      [32]byte
}

func (s identitySnapshot) same(other identitySnapshot) bool {
	return s.google == other.google && s.claude == other.claude && s.openai == other.openai && s.credentialsDigest == other.credentialsDigest
}

func NewClient(reg *registry.Registry) (*Client, error) {
	return newOCRClient(reg, ""), nil
}

func newOCRClient(reg *registry.Registry, key string) *Client {
	var terms map[string]registry.OCRTerms
	if reg != nil {
		terms = reg.OCRProviderTerms
	}
	return &Client{terms: terms, capRegistry: reg, profileMode: loadProfilesMode, credentials: func() ([]byte, error) { return readCredentials(os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")) }, now: time.Now, http: directClient(10 * time.Minute), apiKey: key, token: googleToken, requireAudit: true}
}
func (c *Client) claudeKey() string {
	if c.apiKey != "" {
		return c.apiKey
	}
	return os.Getenv("ANTHROPIC_API_KEY")
}

func (c *Client) validTerms(id string) error {
	terms, ok := c.terms[id]
	if !ok {
		return errors.New("missing OCR terms")
	}
	if err := registry.ValidateOCRTerms(map[string]registry.OCRTerms{id: terms}); err != nil {
		return err
	}
	now := c.now().UTC()
	approved, e1 := time.Parse("2006-01-02", terms.ApprovedOn)
	expiry, e2 := time.Parse("2006-01-02", terms.ReviewUntil)
	if e1 != nil || e2 != nil || now.Before(approved) || !now.Before(expiry.AddDate(0, 0, 1)) {
		return errors.New("OCR terms outside approval period")
	}
	return nil
}

func (c *Client) checkLocal() (identitySnapshot, error) {
	return c.checkLocalFor(true)
}

func (c *Client) checkLocalFor(openAI bool) (identitySnapshot, error) {
	load := c.profiles
	if c.profileMode != nil {
		load = func() (map[string]Profile, error) { return c.profileMode(openAI) }
	}
	profiles, err := load()
	if err != nil {
		return identitySnapshot{}, err
	}
	googleProfile := profiles["google-vision-trachuan"]
	claudeProfile := profiles["claude-commercial-standard"]
	var openaiProfile Profile
	if openAI {
		openaiProfile = profiles["openai-frameworks-standard"]
	}
	creds, err := c.credentials()
	if err != nil {
		return identitySnapshot{}, errors.New("cannot read Google credentials")
	}
	latestProfiles, err := load()
	if err != nil {
		return identitySnapshot{}, err
	}
	if googleProfile != latestProfiles["google-vision-trachuan"] || claudeProfile != latestProfiles["claude-commercial-standard"] || (openAI && openaiProfile != latestProfiles["openai-frameworks-standard"]) {
		return identitySnapshot{}, errors.New("OCR profiles changed during credential read")
	}
	snapshot := identitySnapshot{google: googleProfile, claude: claudeProfile, openai: openaiProfile, credentials: bytes.Clone(creds), credentialsDigest: sha256.Sum256(creds)}
	if err := snapshot.google.MatchGoogle(snapshot.credentials); err != nil {
		return identitySnapshot{}, err
	}
	return snapshot, nil
}
func (c *Client) Preflight(ctx context.Context) error { _, err := c.preflight(ctx); return err }
func (c *Client) preflight(ctx context.Context) (identitySnapshot, error) {
	return c.preflightWithKey(ctx, c.claudeKey())
}

func (c *Client) preflightWithKey(ctx context.Context, key string) (identitySnapshot, error) {
	if err := c.validTerms(claudeTermsID); err != nil {
		return identitySnapshot{}, err
	}
	if key == "" {
		return identitySnapshot{}, errors.New("ANTHROPIC_API_KEY is required")
	}
	if err := c.checkScope(ctx); err != nil {
		return identitySnapshot{}, err
	}
	if err := validateCurrentRecipe(); err != nil {
		return identitySnapshot{}, err
	}
	snapshot, err := c.checkLocalFor(false)
	if err != nil {
		return identitySnapshot{}, err
	}
	payload, err := json.Marshal(map[string]any{"model": "claude-opus-5-5", "messages": []any{map[string]any{"role": "user", "content": Instruction}}})
	if err != nil {
		return identitySnapshot{}, errors.New("cannot encode identity preflight")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.anthropic.com/v1/messages/count_tokens", bytes.NewReader(payload))
	if err != nil {
		return identitySnapshot{}, errors.New("cannot create identity preflight")
	}
	req.GetBody = nil
	req.Header.Set("x-api-key", key)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.send(req, snapshot, "preflight")
	if err != nil {
		return identitySnapshot{}, errors.New("identity preflight failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if matchErr := snapshot.claude.MatchClaude(resp.Header); matchErr != nil {
		return identitySnapshot{}, matchErr
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || (resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength) {
		return identitySnapshot{}, errors.New("identity preflight failed")
	}
	if resp.StatusCode != http.StatusOK {
		if claudeBillingRefusal(resp.StatusCode, data) {
			if err := recordBillingRefusal(ctx, "claude_credit_balance", c.now(), c.requireAudit); err != nil {
				return identitySnapshot{}, err
			}
			return identitySnapshot{}, errClaudeBillingRefusal
		}
		return identitySnapshot{}, errors.New("identity preflight refused")
	}
	tree, parseErr := parseProviderJSON(data, countProvider)
	if parseErr != nil {
		return identitySnapshot{}, errors.New("identity preflight failed")
	}
	if _, countErr := tokenCountFromProvider(tree); countErr != nil {
		return identitySnapshot{}, errors.New("identity preflight failed")
	}
	if err := recordPreflightOK(ctx, c.now(), c.requireAudit); err != nil {
		return identitySnapshot{}, err
	}
	return snapshot, nil
}
