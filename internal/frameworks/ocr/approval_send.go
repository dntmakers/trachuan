package ocr

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

type approvalBody struct {
	body   io.ReadCloser
	client *Client
}

func (b approvalBody) Read(data []byte) (int, error) {
	if err := b.client.validTerms(); err != nil {
		return 0, err
	}
	return b.body.Read(data)
}
func (b approvalBody) Close() error { return b.body.Close() }

func (c *Client) send(req *http.Request) (*http.Response, context.CancelFunc, error) {
	if err := c.validTerms(); err != nil {
		return nil, func() {}, err
	}
	var deadline time.Time
	for _, id := range []string{googleTermsID, claudeTermsID} {
		terms, ok := c.terms[id]
		if !ok {
			return nil, func() {}, errors.New("missing OCR terms")
		}
		expiry, err := time.Parse("2006-01-02", terms.ReviewUntil)
		if err != nil {
			return nil, func() {}, errors.New("invalid OCR terms")
		}
		expiry = expiry.AddDate(0, 0, 1)
		if deadline.IsZero() || expiry.Before(deadline) {
			deadline = expiry
		}
	}
	ctx, cancel := context.WithDeadline(req.Context(), deadline)
	guarded := req.Clone(ctx)
	guarded.GetBody = nil
	if req.Body != nil {
		guarded.Body = approvalBody{body: req.Body, client: c}
	}
	resp, err := c.http.Do(guarded)
	if err != nil {
		cancel()
		return nil, func() {}, err
	}
	return resp, cancel, nil
}
