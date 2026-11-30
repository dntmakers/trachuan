package ocr

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
)

var errOpenAIBillingRefusal = errors.New("openai billing refusal")

type openaiBillingRefusal struct{ Code string }

func (e *openaiBillingRefusal) Error() string { return e.Code }
func (e *openaiBillingRefusal) Unwrap() error { return errOpenAIBillingRefusal }

func (c *Client) openaiPreflight(ctx context.Context, key string) error {
	if scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope); ok {
		scope.openaiPreflight = false
	}
	if err := c.validOpenAITerms(); err != nil {
		return err
	}
	if key == "" {
		return errors.New("missing OpenAI key")
	}
	if err := c.checkScope(ctx); err != nil {
		return err
	}
	snapshot, err := c.checkLocal()
	if err != nil {
		return err
	}
	return c.openaiPreflightSnapshot(ctx, key, snapshot)
}

func (c *Client) openaiPreflightSnapshot(ctx context.Context, key string, snapshot identitySnapshot) error {
	profile := snapshot.openai
	if profile.OrganizationID == "" || profile.ProjectID == "" {
		return errors.New("missing OpenAI identity")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.openai.com/v1/models/gpt-6-astra", nil)
	if err != nil {
		return errors.New("cannot create OpenAI preflight")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("OpenAI-Organization", profile.OrganizationID)
	req.Header.Set("OpenAI-Project", profile.ProjectID)
	resp, err := c.send(req, snapshot, "openai_preflight")
	if err != nil {
		return errors.New("OpenAI preflight failed")
	}
	defer func() { _ = resp.Body.Close() }()
	org := resp.Header.Values("OpenAI-Organization")
	project := resp.Header.Values("OpenAI-Project")
	if len(org) != 1 || org[0] != profile.OrganizationID || (len(project) > 0 && (len(project) != 1 || project[0] != profile.ProjectID)) {
		return errors.New("OpenAI identity mismatch")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || (resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength) {
		return errors.New("invalid OpenAI preflight")
	}
	tree, err := parseProviderJSON(data, countProvider)
	if err != nil || tree == nil || !tree.valid {
		return errors.New("invalid OpenAI preflight")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		e, fieldErr := tree.field("error")
		if fieldErr == nil && e != nil {
			code, codeErr := openaiString(e, "code")
			if codeErr == nil {
				switch code {
				case "credit_balance_exhausted", "organization_spend_limit_exceeded", "project_spend_limit_exceeded", "organization_usage_limit_exceeded":
					if recordErr := recordBillingRefusal(ctx, code, c.now(), c.requireAudit); recordErr != nil {
						return recordErr
					}
					return &openaiBillingRefusal{Code: code}
				}
			}
		}
	}
	if resp.StatusCode != http.StatusOK {
		return errors.New("OpenAI preflight refused")
	}
	id, err := openaiString(tree, "id")
	if err != nil || id != "gpt-6-astra" {
		return errors.New("OpenAI model mismatch")
	}
	if err := recordPreflightOK(ctx, c.now(), c.requireAudit); err != nil {
		return err
	}
	if scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope); ok {
		scope.openaiIdentity = snapshot
		scope.openaiKeyDigest = sha256.Sum256([]byte(key))
		scope.openaiPreflight = true
	}
	return nil
}
