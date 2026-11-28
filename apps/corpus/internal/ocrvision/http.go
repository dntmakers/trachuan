package ocrvision

import (
	"net/http"

	"danny.vn/trachuan/internal/ocrrequest"
)

func directHTTPClient(base *http.Client) *http.Client {
	return ocrrequest.DirectHTTPClient(base)
}
