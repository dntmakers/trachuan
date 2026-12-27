package ocr

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestVision_RequiresPreflightAndFixedFeature(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(data)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	profiles := map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}
	calls := 0
	status := http.StatusOK
	response := `{"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) { return profiles, nil }, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a@example.test","project_id":"p"}`), nil
	}, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, apiKey: "synthetic", token: func(context.Context, []byte) (string, error) { return "synthetic", nil }, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if r.URL.String() != "https://vision.googleapis.com/v1/images:annotate" || !strings.Contains(string(body), "DOCUMENT_TEXT_DETECTION") || !strings.Contains(string(body), "builtin/latest") {
			t.Fatal("invalid Vision request")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(response)), Request: r}, nil
	})}}
	text, err := c.Recognize(context.Background(), []byte("invented jpeg"))
	if err != nil || text != "invented" || calls != 1 {
		t.Fatalf("text=%q calls=%d err=%v", text, calls, err)
	}
	for _, tc := range []struct {
		status         int
		response, kind string
	}{
		{http.StatusOK, `{"responses":[null]}`, "invalid_result"},
		{http.StatusOK, `{"error":null,"ERROR":{},"responses":[{}]}`, "invalid_result"},
		{http.StatusOK, `{"responses":[{"error":null,"ERROR":{}}]}`, "invalid_result"},
		{http.StatusOK, `{"responses":[{}],"extra":{"field":1,"FIELD":2}}`, "invalid_result"},
		{http.StatusOK, `{"error":{"code":400}}`, "provider_error"},
		{http.StatusOK, `{"error":{"code":400},"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`, "provider_error"},
		{http.StatusOK, `{"responses":[{"error":{"code":400},"fullTextAnnotation":{"text":"invented"}}]}`, "provider_error"},
		{http.StatusOK, `{"responses":[{"error":{"code":400}}]}`, "provider_error"},
		{http.StatusBadRequest, `{}`, "provider_error"},
	} {
		status, response = tc.status, tc.response
		_, responseErr := c.Recognize(context.Background(), []byte("invented jpeg"))
		var failure visionFailure
		if !errors.As(responseErr, &failure) || failure.kind != tc.kind {
			t.Fatalf("failure=%v want=%s", responseErr, tc.kind)
		}
	}
	status, response = http.StatusOK, `{"responses":[{}],"unused":[`+strings.Repeat("0,", visionMaxNodes)+`0]}`
	_, overErr := c.Recognize(context.Background(), []byte("invented jpeg"))
	var overFailure visionFailure
	if !errors.As(overErr, &overFailure) || overFailure.kind != "invalid_result" {
		t.Fatalf("over-limit response error=%v", overErr)
	}
	status, response = http.StatusOK, `{"responses":[{}]}`
	if empty, emptyErr := c.Recognize(context.Background(), []byte("invented jpeg")); emptyErr != nil || empty != "" {
		t.Fatalf("empty page=%q error=%v", empty, emptyErr)
	}
	calls = 0
	c.now = func() time.Time { return time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC) }
	if _, err := c.Recognize(context.Background(), []byte("invented jpeg")); err == nil || calls != 0 {
		t.Fatalf("expired Vision send: calls=%d err=%v", calls, err)
	}
}
