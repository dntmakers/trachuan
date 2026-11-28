package ocr

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestTransport_NoHTTP2DebugSecrets(t *testing.T) {
	if os.Getenv("OCR_HTTP2_TEST_CHILD") == "1" {
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusNoContent)
		}))
		server.EnableHTTP2 = true
		server.StartTLS()
		defer server.Close()
		if err := os.Setenv("ANTHROPIC_API_KEY", "synthetic-key-7482"); err != nil {
			t.Fatal(err)
		}
		c, err := NewClient(nil)
		if err != nil {
			t.Fatal(err)
		}
		roots := x509.NewCertPool()
		roots.AddCert(server.Certificate())
		tr := c.http.Transport.(*http.Transport)
		tr.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
		req, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("synthetic-scan-9563"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer synthetic-key-7482")
		resp, err := c.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-test.run=^TestTransport_NoHTTP2DebugSecrets$")
	cmd.Env = append(os.Environ(), "OCR_HTTP2_TEST_CHILD=1", "GODEBUG=http2debug=2")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child failed: %v", err)
	}
	for _, secret := range [][]byte{[]byte("synthetic-key-7482"), []byte("synthetic-scan-9563")} {
		if bytes.Contains(output, secret) {
			t.Fatal("HTTP debug output exposed synthetic content")
		}
	}
}
