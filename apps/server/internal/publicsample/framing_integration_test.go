//go:build integration

package publicsample

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"danny.vn/trachuan/apps/server/internal/publicsummary"
	"danny.vn/trachuan/internal/testwait"
)

func TestHandler_ChunkedBodyRejectedBeforeDrain(t *testing.T) {
	for _, tc := range []struct {
		enabled bool
		method  string
		status  int
	}{{false, http.MethodGet, 400}, {true, http.MethodGet, 400}, {true, http.MethodPost, 405}} {
		t.Run(fmt.Sprint(tc.enabled, tc.method), func(t *testing.T) {
			s := httptest.NewServer(NewHandler(tc.enabled, publicsummary.NewAdmission()))
			defer s.Close()
			u, err := url.Parse(s.URL)
			if err != nil {
				t.Fatal(err)
			}
			guard := testwait.Context(t, context.Background())
			conn, err := (&net.Dialer{}).DialContext(guard, "tcp", u.Host)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			deadline, ok := guard.Deadline()
			if !ok {
				t.Fatal("test guard has no deadline")
			}
			if callErr := conn.SetDeadline(deadline); callErr != nil {
				t.Fatal(callErr)
			}
			if _, callErr := fmt.Fprintf(conn, "%s /api/v1/public/sample HTTP/1.1\r\nHost: example.test\r\nTransfer-Encoding: chunked\r\n\r\n", tc.method); callErr != nil {
				t.Fatal(callErr)
			}
			response, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = response.Body.Close() }()
			if response.StatusCode != tc.status {
				t.Fatalf("status %d", response.StatusCode)
			}
		})
	}
}
