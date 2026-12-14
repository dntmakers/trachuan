package ocr

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestVision_RejectsInvalidUTF8(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(data)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, token: func(context.Context, []byte) (string, error) { return "synthetic", nil }, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return nil, err
		}
		body := append([]byte(`{"responses":[{"fullTextAnnotation":{"text":"`), 0xff)
		body = append(body, []byte(`"}}]}`)...)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}, Request: r}, nil
	})}}
	if _, err := c.Recognize(context.Background(), []byte("invented")); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
}

func TestVision_NoClaudePreflight(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(data)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, token: func(context.Context, []byte) (string, error) { return "synthetic", nil }, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "vision.googleapis.com" {
			t.Errorf("unexpected provider %s", r.URL.Host)
		}
		if _, testErr := io.Copy(io.Discard, r.Body); testErr != nil {
			return nil, testErr
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`)), Header: http.Header{}, Request: r}, nil
	})}}
	text, err := c.Recognize(context.Background(), []byte("invented"))
	if err != nil || text != "invented" || calls != 1 {
		t.Fatalf("text=%q calls=%d error=%v", text, calls, err)
	}
}
