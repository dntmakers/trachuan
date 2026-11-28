//go:build manual

package releasefetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
)

func TestLiveAWSPrivatePipe(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bucket/key" {
			t.Errorf("unexpected request path %q", r.URL.Path)
		}
		w.Header().Set("ETag", `"etag"`)
		w.Header().Set("Content-Length", "4")
		if r.Method == http.MethodGet {
			if r.Header.Get("Range") != "bytes=0-3" || r.Header.Get("If-Match") != `"etag"` {
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
			w.Header().Set("Content-Range", "bytes 0-3/4")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = io.WriteString(w, "dump")
		}
	}))
	defer server.Close()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	ca := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(ca, cert, 0600); err != nil {
		t.Fatal(err)
	}
	stage, err := newStaging(filepath.Join(dir, "output"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := stage.close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	config, err := stage.awsConfig("ap-singapore-1")
	if err != nil {
		t.Fatal(err)
	}
	credentials := filepath.Join(dir, "credentials")
	if err = os.WriteFile(credentials, []byte("[trachuan-release-upload]\naws_access_key_id = synthetic\naws_secret_access_key = synthetic\n"), 0600); err != nil {
		t.Fatal(err)
	}
	aws := transport{path: os.Getenv("CORPUS_AWS"), kind: "aws", env: []string{"HOME=" + dir, "PATH=/usr/bin:/bin", "AWS_CONFIG_FILE=" + config, "AWS_SHARED_CREDENTIALS_FILE=" + credentials, "AWS_PROFILE=trachuan-release-upload", "AWS_EC2_METADATA_DISABLED=true", "AWS_CA_BUNDLE=" + ca, "AWS_PAGER="}, check: releaseverify.CheckTransportExecutable, run: runCommand}
	client := objectClient{aws: aws, bucket: "bucket", endpoint: server.URL, get: runGet}
	sum := sha256.Sum256([]byte("dump"))
	var dst bytes.Buffer
	if err := client.fetch(context.Background(), "key", 4, hex.EncodeToString(sum[:]), &dst); err != nil {
		t.Fatal(err)
	}
	if dst.String() != "dump" {
		t.Fatal("incorrect body")
	}
}
