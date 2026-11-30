package ocr

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"time"
)

func (c *Client) validOpenAITerms() error {
	terms, ok := c.terms[openAITermsID]
	if !ok {
		return errors.New("missing OpenAI terms")
	}
	approved, e1 := time.Parse("2006-01-02", terms.ApprovedOn)
	expiry, e2 := time.Parse("2006-01-02", terms.ReviewUntil)
	now := c.now().UTC()
	if e1 != nil || e2 != nil || now.Before(approved) || !now.Before(expiry.AddDate(0, 0, 1)) {
		return errors.New("OpenAI terms outside approval period")
	}
	return nil
}

func (c *Client) openaiSend(ctx context.Context, key string, pages []Page) error {
	if ctx == nil || key == "" {
		return errors.New("missing OpenAI send scope")
	}
	scope, ok := ctx.Value(ledgerScopeKey{}).(*ledgerScope)
	if !ok || scope.ledger == nil || !scope.openaiPreflight || scope.openaiKeyDigest != sha256.Sum256([]byte(key)) || scope.parent == "" {
		return errors.New("missing OpenAI preparation")
	}
	attempts, err := scope.ledger.attempts()
	if err != nil {
		return err
	}
	attempt, ok := attempts[scope.parent]
	if !ok || attempt.record.Kind != "openai" || attempt.state != stateInFlight || attempt.record.CheckKey != scope.checkKey || attempt.record.InputDigest != scope.inputDigest || attempt.record.PreflightID != scope.preflightID {
		return errors.New("OpenAI debit mismatch")
	}
	pages = clonePages(pages)
	body, err := openaiBody(pages)
	if err != nil || hashLine(body) != attempt.record.CreateBodySHA256 {
		return errors.New("OpenAI body mismatch")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.openai.com/v1/responses", bytes.NewReader(body))
	if err != nil {
		return errors.New("cannot create OpenAI request")
	}
	req.GetBody = nil
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("OpenAI-Organization", scope.openaiIdentity.openai.OrganizationID)
	req.Header.Set("OpenAI-Project", scope.openaiIdentity.openai.ProjectID)
	req.Header.Set("Content-Type", "application/json")
	scope.openaiPreflight = false
	scope.sendID = ""
	resp, err := c.send(req, scope.openaiIdentity, "openai_checker")
	if !wasDelivered(ctx, "checker") {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return errors.Join(errors.New("OpenAI request not sent"), scope.ledger.appendOne(ledgerRecord{Kind: "not_sent", ID: scope.parent, Parent: scope.sendID, At: c.now().UTC().Format(time.RFC3339Nano)}))
	}
	if err != nil {
		return errors.Join(errors.New("OpenAI request failed"), scope.ledger.appendOne(ledgerRecord{Kind: "uncertain", ID: scope.parent, At: c.now().UTC().Format(time.RFC3339Nano)}))
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024+1))
	if err != nil || len(data) > 16*1024*1024 || (resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength) {
		return errors.Join(errors.New("incomplete OpenAI response"), scope.ledger.appendOne(ledgerRecord{Kind: "uncertain", ID: scope.parent, At: c.now().UTC().Format(time.RFC3339Nano)}))
	}
	if resp.StatusCode != http.StatusOK {
		return settleProviderRefusal(scope.ledger, scope.parent, c.now())
	}
	return settleOpenAI(scope.ledger, attempt.record, pages, data, true, c.now())
}
