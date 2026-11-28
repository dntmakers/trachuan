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

func TestClaudeCount_GuardsPageSubmission(t *testing.T) {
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
	client := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) { return profiles, nil }, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a@example.test","project_id":"p"}`), nil
	}, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, apiKey: "synthetic", http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		body := `{"input_tokens":123}`
		if r.URL.Path == "/v1/messages" {
			body = `{"content":[{"type":"text","text":"{\"coverage\":[{\"page\":1}],\"findings\":[]}"}]}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}}
	count, err := client.CountTokens(context.Background(), []Page{{Image: []byte("invented image"), Text: "invented text"}})
	if err != nil || count != 123 || calls != 2 {
		t.Fatalf("count %d calls %d error %v", count, calls, err)
	}
	if _, err := client.claudeRequest(context.Background(), []Page{{Image: []byte("invented image"), Text: "invented text"}}, true); err != nil || calls != 4 {
		t.Fatalf("check calls %d error %v", calls, err)
	}
	checks := 0
	client.now = func() time.Time {
		checks++
		if checks > 3 {
			return time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
		}
		return time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
	}
	if _, err := client.CountTokens(context.Background(), []Page{{Image: []byte("invented"), Text: "invented"}}); err == nil || calls != 5 {
		t.Fatalf("expired request: calls %d error %v", calls, err)
	}
}
