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
	b.once.Do(func() {
		actual, err := b.client.checkLocal()
		if err != nil {
			b.gateErr = err
			return
		}
		if !b.expected.same(actual) {
			b.gateErr = errors.New("OCR identity changed before send")
			return
		}
		if auditErr := b.client.auditSend(b.ctx, b.operation); auditErr != nil {
			b.gateErr = auditErr
			return
		}
		latest, err := b.client.checkLocal()
		if err != nil {
			b.gateErr = err
			return
		}
		if err := b.client.checkScope(b.ctx); err != nil {
			b.gateErr = err
			return
		}
		if !b.expected.same(latest) {
			b.gateErr = errors.New("OCR identity changed during ledger sync")
			return
		}
		if err := b.client.validTerms(); err != nil {
			b.gateErr = err
		}
	})
	if b.gateErr != nil {
		return 0, b.gateErr
	}
	n, err := b.body.Read(data)
	if n > 0 {
		markDelivery(b.ctx, b.operation)
	}
	return n, err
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
	if req.Body == nil {
		return nil, errors.New("missing OCR request body")
	}
	guarded := req.Clone(req.Context())
	guarded.GetBody = nil
	guarded.Body = &approvalBody{body: req.Body, client: c, expected: expected, ctx: req.Context(), operation: operation}
	resp, err := c.http.Do(guarded)
	_ = guarded.Body.Close()
	return resp, err
}
