package ocrcheck

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"runtime"
	"testing"
)

func TestDirectWire_Golden(t *testing.T) {
	c := sdkForTest(func(r *http.Request) (*http.Response, error) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if r.Method != "POST" || r.URL.String() != "https://api.anthropic.com/v1/messages" {
			t.Fatal("unexpected direct request metadata")
		}
		assertLawHeaders(t, r)
		if fmt.Sprintf("%x", sha256.Sum256(data)) != "bf7e90a517c6be949f2d8b43ffb35a90b68a4e3258688757dc23a1faa13f74e5" {
			t.Fatal("direct request bytes changed")
		}
		return sdkResponse(200, "text/event-stream", streamMessage(true)), nil
	})
	_, err := c.Direct(context.Background(), Request{Model: "claude-sonnet-5-5", Effort: "medium", Images: [][]byte{[]byte("invented page")}, Text: []byte("invented OCR")})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRequestWire_Golden(t *testing.T) {
	c := sdkForTest(func(r *http.Request) (*http.Response, error) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if r.Method != "POST" || r.URL.String() != "https://api.anthropic.com/v1/messages/count_tokens" {
			t.Fatal("unexpected request metadata")
		}
		assertLawHeaders(t, r)
		if fmt.Sprintf("%x", sha256.Sum256(data)) != "d16d6a8185e9419c9aee1b9bacf8e5aee5e91de8c49e8110c8285f2862550260" {
			t.Fatal("Claude request bytes changed")
		}
		return sdkResponse(200, "application/json", `{"input_tokens":1}`), nil
	})
	if _, err := c.CountTokens(context.Background(), Request{Model: "claude-sonnet-5-5", Effort: "medium", Images: [][]byte{[]byte("invented page")}, Text: []byte("invented OCR")}); err != nil {
		t.Fatal(err)
	}
}

func assertLawHeaders(t *testing.T, r *http.Request) {
	t.Helper()
	osName := map[string]string{"darwin": "MacOS", "linux": "Linux", "windows": "Windows", "freebsd": "FreeBSD", "openbsd": "OpenBSD", "ios": "iOS", "android": "Android"}[runtime.GOOS]
	if osName == "" {
		osName = "Other:" + runtime.GOOS
	}
	arch := map[string]string{"386": "x32", "amd64": "x64", "arm": "arm", "arm64": "arm64"}[runtime.GOARCH]
	if arch == "" {
		arch = "other:" + runtime.GOARCH
	}
	headers := r.Header.Clone()
	headers.Del("Authorization")
	want := http.Header{"Accept": {"application/json"}, "Anthropic-Version": {"2026-10-21"}, "Content-Type": {"application/json"}, "User-Agent": {"Anthropic/Go 2.9.0"}, "X-Stainless-Arch": {arch}, "X-Stainless-Lang": {"go"}, "X-Stainless-Os": {osName}, "X-Stainless-Package-Version": {"2.9.0"}, "X-Stainless-Retry-Count": {"0"}, "X-Stainless-Runtime": {"go"}, "X-Stainless-Runtime-Version": {runtime.Version()}}
	if !reflect.DeepEqual(headers, want) {
		t.Fatalf("unexpected non-secret headers: %v", headers)
	}
}
