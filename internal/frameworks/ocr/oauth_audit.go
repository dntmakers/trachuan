package ocr

import (
	"errors"
	"net/http"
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
	return t.base.RoundTrip(req)
}
