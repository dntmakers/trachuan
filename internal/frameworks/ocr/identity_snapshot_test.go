package ocr

import (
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

func TestPreflight_RefusesBodyAfterApprovalExpiry(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
	var sent, calls int
	var bodyErr error
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return now }, apiKey: "synthetic", http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		now = now.Add(2 * time.Second)
		data, readErr := io.ReadAll(r.Body)
		sent += len(data)
		bodyErr = readErr
		return nil, readErr
	})}}
	if err := c.Preflight(context.Background()); err == nil || calls != 1 || sent != 0 || bodyErr == nil || !strings.Contains(bodyErr.Error(), "OCR terms outside approval period") {
		t.Fatalf("calls=%d sent=%d body error=%v error=%v", calls, sent, bodyErr, err)
	}
}

func TestPreflight_RefusesProfileChangeDuringCredentialRead(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	profiles := map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return profiles, nil
	}, credentials: func() ([]byte, error) {
		profiles["google-vision-trachuan"] = Profile{ClientEmail: "b", ProjectID: "p"}
		return []byte(`{"type":"service_account","client_email":"b","project_id":"p"}`), nil
	}, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }}
	if _, err := c.checkLocal(); err == nil {
		t.Fatal("accepted profile changed during credential read")
	}
}

func TestPreflight_RefusesIdentityChanges(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"profile-and-credentials", "credentials-during-token"} {
		t.Run(change, func(t *testing.T) {
			profiles := map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}
			credentials := []byte(`{"type":"service_account","client_email":"a@example.test","project_id":"p","private_key":"first"}`)
			calls := 0
			var sent int64
			c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
				out := map[string]Profile{}
				for k, v := range profiles {
					out[k] = v
				}
				return out, nil
			}, credentials: func() ([]byte, error) { return credentials, nil }, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, apiKey: "synthetic", token: func(_ context.Context, _ []byte) (string, error) {
				if change == "credentials-during-token" {
					credentials = []byte(`{"type":"service_account","client_email":"a@example.test","project_id":"p","private_key":"second"}`)
				} else {
					profiles["google-vision-trachuan"] = Profile{ClientEmail: "b@example.test", ProjectID: "p"}
					credentials = []byte(`{"type":"service_account","client_email":"b@example.test","project_id":"p"}`)
				}
				return "synthetic", nil
			}, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				count, readErr := io.Copy(io.Discard, r.Body)
				sent += count
				if readErr != nil {
					return nil, readErr
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(`{"input_tokens":1}`)), Request: r}, nil
			})}}
			if _, err := c.Recognize(context.Background(), []byte("invented")); err == nil || calls != 1 || sent != 0 {
				t.Fatalf("calls=%d sent=%d error=%v", calls, sent, err)
			}
		})
	}
}

func TestPreflight_RefusesExpiryDuringCredentialRead(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
	calls := 0
	var sent int64
	var bodyErr error
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		now = now.Add(2 * time.Second)
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return now }, apiKey: "synthetic", http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		var readErr error
		sent, readErr = io.Copy(io.Discard, r.Body)
		bodyErr = readErr
		return nil, readErr
	})}}
	if _, err := c.preflight(context.Background()); err == nil || calls != 1 || sent != 0 || bodyErr == nil || !strings.Contains(bodyErr.Error(), "OCR terms outside approval period") {
		t.Fatalf("calls=%d sent=%d body error=%v error=%v", calls, sent, bodyErr, err)
	}
}
