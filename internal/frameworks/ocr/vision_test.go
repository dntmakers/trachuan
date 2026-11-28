package ocr

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestVision_RequiresPreflightAndFixedFeature(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Parse(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	profiles := map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}
	calls := 0
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) { return profiles, nil }, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a@example.test","project_id":"p"}`), nil
	}, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, apiKey: "synthetic", token: func(context.Context, []byte) (string, error) { return "synthetic", nil }, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if calls == 1 {
			return &http.Response{StatusCode: 200, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(`{"input_tokens":1}`)), Request: r}, nil
		}
		if r.URL.String() != "https://vision.googleapis.com/v1/images:annotate" || !strings.Contains(string(body), "DOCUMENT_TEXT_DETECTION") || !strings.Contains(string(body), "builtin/latest") {
			t.Fatal("invalid Vision request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`)), Request: r}, nil
	})}}
	text, err := c.Recognize(context.Background(), []byte("invented jpeg"))
	if err != nil || text != "invented" || calls != 2 {
		t.Fatalf("text=%q calls=%d err=%v", text, calls, err)
	}
	calls = 0
	checks := 0
	c.now = func() time.Time {
		checks++
		if checks > 5 {
			return time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
		}
		return time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
	}
	if _, err := c.Recognize(context.Background(), []byte("invented jpeg")); err == nil || calls != 1 {
		t.Fatalf("expired Vision send: calls=%d err=%v", calls, err)
	}
}
