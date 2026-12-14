package transport

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestFetch_GzipFraming(t *testing.T) {
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write([]byte(strings.Repeat("x", 1000))); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	packed := compressed.String()
	badChecksum := []byte(packed)
	badChecksum[len(badChecksum)-5] ^= 0xff
	for _, tc := range []struct {
		name                     string
		status                   int
		body                     string
		declared, wire, expanded int
		fail                     bool
	}{
		{"200 wire", 200, packed, len(packed), 5, 2000, true}, {"302 wire", 302, packed, len(packed), 5, 2000, true}, {"403 wire", 403, packed, len(packed), 5, 2000, true}, {"502 wire", 502, packed, len(packed), 5, 2000, true},
		{"expanded", 200, packed, len(packed), 1000, 5, true},
		{"302 opaque", 302, packed, len(packed), 1000, 5, false}, {"502 opaque", 502, "bad gzip", 8, 1000, 5, false},
		{"200 corrupt", 200, "bad gzip", 8, 1000, 2000, true}, {"404 corrupt", 404, "bad gzip", 8, 1000, 2000, true},
		{"checksum corrupt", 200, string(badChecksum), len(packed), 1000, 2000, true},
		{"trailing corrupt", 200, packed + "junk", len(packed) + 4, 1000, 2000, true},
		{"truncated member corrupt", 200, packed[:len(packed)-3], len(packed) - 3, 1000, 2000, true},
		{"200 cut", 200, packed[:len(packed)-3], len(packed), 1000, 2000, true}, {"404 cut", 404, packed[:len(packed)-3], len(packed), 1000, 2000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixture(t, func(conn net.Conn) {
				if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
					return
				}
				_, _ = fmt.Fprintf(conn, "HTTP/1.1 %d Status\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n%s", tc.status, tc.declared, tc.body)
			}, Host)
			c, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: int64(tc.wire), MaxExpandedBytes: int64(tc.expanded)})
			if got.Status != tc.status || (err != nil) != tc.fail {
				t.Fatalf("status %d response %+v error %v", tc.status, got, err)
			}
			var want error
			switch {
			case strings.HasSuffix(tc.name, "wire"):
				want = ErrWireTooLarge
			case tc.name == "expanded":
				want = ErrExpandedTooLarge
			case strings.HasSuffix(tc.name, "cut"):
				want = ErrTransfer
			case strings.HasSuffix(tc.name, "corrupt"):
				want = ErrDecode
			}
			if want != nil && !errors.Is(err, want) {
				t.Fatalf("error %v, want %v", err, want)
			}
			if (tc.status == 302 || tc.status == 502) && !tc.fail && (got.ExpandedBytes != 0 || got.Body != nil) {
				t.Fatalf("decoded ineligible response: %+v", got)
			}
		})
	}
}

func TestFetch_GzipChunkedFraming(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"cut chunk", "8\r\nbad gzip\r\n", ErrTransfer},
		{"complete corrupt", "8\r\nbad gzip\r\n0\r\n\r\n", ErrDecode},
		{"early corrupt then cut", "20\r\nnot-a-gzip-header", ErrTransfer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixture(t, func(conn net.Conn) {
				if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
					return
				}
				_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\nTransfer-Encoding: chunked\r\n\r\n"+tc.body)
			}, Host)
			c, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
			if !errors.Is(err, tc.want) || got.Body != nil {
				t.Fatalf("response %+v error %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestFetch_WAFHeaders(t *testing.T) {
	cases := []struct {
		name, data string
		waf        bool
	}{
		{"interim empty", "HTTP/1.1 103 Early Hints\r\nx-AmZn-wAf-AcTiOn:\r\n\r\nHTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n", true},
		{"final unknown", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: mystery\r\nContent-Length: 0\r\n\r\n", true},
		{"final denial", "HTTP/1.1 403 Forbidden\r\nX-Amzn-Waf-Action: challenge\r\nContent-Length: 0\r\n\r\n", true},
		{"absent", "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixture(t, func(conn net.Conn) {
				if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
					return
				}
				_, _ = io.WriteString(conn, tc.data)
			}, Host)
			c, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
			_, waf := got.Header[http.CanonicalHeaderKey("X-Amzn-Waf-Action")]
			for _, headers := range got.InterimHeaders {
				if _, present := headers[http.CanonicalHeaderKey("X-Amzn-Waf-Action")]; present {
					waf = true
				}
			}
			if err != nil || waf != tc.waf {
				t.Fatalf("WAF present=%v error %v", waf, err)
			}
			if tc.name == "final unknown" && got.Header.Get("X-Amzn-Waf-Action") != "mystery" {
				t.Fatalf("missing header: %+v", got)
			}
		})
	}
}

func TestFetch_RetryAfterValues(t *testing.T) {
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 103 Early Hints\r\nRetry-After: 1\r\nRetry-After:\r\n\r\nHTTP/1.1 200 OK\r\nRetry-After: 2\r\nRetry-After: Wed, 21 Oct 2015 07:28:00 GMT\r\nContent-Length: 0\r\n\r\n")
	}, Host)
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if err != nil || len(got.InterimRetryAfter) != 2 || got.InterimRetryAfter[0] != "1" || got.InterimRetryAfter[1] != "" || len(got.FinalRetryAfter) != 2 || got.FinalRetryAfter[0] != "2" || got.FinalRetryAfter[1] != "Wed, 21 Oct 2015 07:28:00 GMT" {
		t.Fatalf("response %+v error %v", got, err)
	}
}
