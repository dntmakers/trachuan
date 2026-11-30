package ocr

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
)

type approvalBody struct {
	body      io.ReadCloser
	client    *Client
	expected  identitySnapshot
	ctx       context.Context
	operation string
	mu        sync.Mutex
	closed    bool
	once      sync.Once
	gateErr   error
}

func (b *approvalBody) Read(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return 0, io.ErrClosedPipe
	}
	if len(data) == 0 {
		return 0, nil
	}
	b.once.Do(func() { b.gateErr = b.client.approveSend(b.ctx, b.expected, true, b.operation) })
	if b.gateErr != nil {
		return 0, b.gateErr
	}
	n, err := b.body.Read(data)
	if n > 0 {
		markDelivery(b.ctx, b.operation)
	}
	return n, err
}
func (c *Client) approveSend(ctx context.Context, expected identitySnapshot, body bool, operation string) error {
	if operation == "openai_preflight" || operation == "openai_checker" {
		if err := c.validOpenAITerms(); err != nil {
			return err
		}
	}
	openAI := operation == "openai_preflight" || operation == "openai_checker"
	termsID := claudeTermsID
	if operation == "vision" {
		termsID = googleTermsID
	} else if openAI {
		termsID = openAITermsID
	}
	actual, err := c.checkLocalFor(openAI)
	if err != nil {
		return err
	}
	if !expected.same(actual) {
		return errors.New("OCR identity changed before send")
	}
	if checkErr := c.checkScope(ctx); checkErr != nil {
		return checkErr
	}
	if checkErr := c.validTerms(termsID); checkErr != nil {
		return checkErr
	}
	if body {
		if checkErr := c.recordBodyApproval(ctx); checkErr != nil {
			return checkErr
		}
	}
	if checkErr := c.validTerms(termsID); checkErr != nil {
		return checkErr
	}
	if operation == "openai_preflight" || operation == "openai_checker" {
		if termsErr := c.validOpenAITerms(); termsErr != nil {
			return termsErr
		}
	}
	latest, err := c.checkLocalFor(openAI)
	if err != nil {
		return err
	}
	if !expected.same(latest) {
		return errors.New("OCR identity changed before body send")
	}
	return c.validTerms(termsID)
}

func (b *approvalBody) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil
	}
	b.closed = true
	return b.body.Close()
}

func (c *Client) send(req *http.Request, expected identitySnapshot, operation string) (*http.Response, error) {
	bodyless := req.Body == nil || req.Body == http.NoBody
	if bodyless && (operation != "openai_preflight" || req.Method != http.MethodGet || req.URL.String() != "https://api.openai.com/v1/models/gpt-6-astra") {
		return nil, errors.New("missing OCR request body")
	}
	if err := c.auditSend(req.Context(), operation); err != nil {
		return nil, err
	}
	if bodyless {
		if err := c.approveSend(req.Context(), expected, false, operation); err != nil {
			return nil, err
		}
		return c.http.Do(req)
	}
	guarded := req.Clone(req.Context())
	guarded.GetBody = nil
	guarded.Body = &approvalBody{body: req.Body, client: c, expected: expected, ctx: req.Context(), operation: operation}
	resp, err := c.http.Do(guarded)
	_ = guarded.Body.Close()
	return resp, err
}
