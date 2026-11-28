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

func TestPreflight_RefusesBodyAfterApprovalExpiry(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Parse(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
	var sent int
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return now }, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		deadline, ok := r.Context().Deadline()
		if !ok || !deadline.Equal(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)) {
			t.Error("approval deadline missing")
		}
		now = now.Add(2 * time.Second)
		data, readErr := io.ReadAll(r.Body)
		sent += len(data)
		return nil, readErr
	})}}
	if err := c.Preflight(context.Background()); err == nil || sent != 0 {
		t.Fatalf("sent=%d error=%v", sent, err)
	}
}

func TestPreflight_RefusesProfileChangeDuringCredentialRead(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Parse(strings.NewReader(string(raw)))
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
	reg, err := registry.Parse(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"profile-and-credentials", "credentials-during-token"} {
		t.Run(change, func(t *testing.T) {
			profiles := map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}
			credentials := []byte(`{"type":"service_account","client_email":"a@example.test","project_id":"p","private_key":"first"}`)
			calls := 0
			c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
				out := map[string]Profile{}
				for k, v := range profiles {
					out[k] = v
				}
				return out, nil
			}, credentials: func() ([]byte, error) { return credentials, nil }, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, apiKey: "synthetic", token: func(_ context.Context, _ []byte) (string, error) {
				if change == "credentials-during-token" {
					credentials = []byte(`{"type":"service_account","client_email":"a@example.test","project_id":"p","private_key":"second"}`)
				}
				return "synthetic", nil
			}, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 && change == "profile-and-credentials" {
					profiles["google-vision-trachuan"] = Profile{ClientEmail: "b@example.test", ProjectID: "p"}
					credentials = []byte(`{"type":"service_account","client_email":"b@example.test","project_id":"p"}`)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(`{"input_tokens":1}`)), Request: r}, nil
			})}}
			if _, err := c.Recognize(context.Background(), []byte("invented")); err == nil || calls != 1 {
				t.Fatalf("calls=%d error=%v", calls, err)
			}
		})
	}
}

func TestPreflight_RefusesExpiryDuringCredentialRead(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Parse(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
	calls := 0
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		now = now.Add(2 * time.Second)
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return now }, http: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { calls++; return nil, nil })}}
	if _, err := c.checkLocal(); err == nil || calls != 0 {
		t.Fatalf("calls=%d error=%v", calls, err)
	}
}
