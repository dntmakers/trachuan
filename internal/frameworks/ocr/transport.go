package ocr

import (
	"crypto/tls"
	"net/http"
	"time"

	"danny.vn/trachuan/internal/ocrrequest"
)

func directClient(timeout time.Duration) *http.Client {
	transport := &http.Transport{Proxy: nil, ForceAttemptHTTP2: false, TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{}}
	return ocrrequest.DirectHTTPClient(&http.Client{Transport: transport, Timeout: timeout})
}
