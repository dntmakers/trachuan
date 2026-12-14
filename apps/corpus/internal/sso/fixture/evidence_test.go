package fixture

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestManifest_InterimWAFEvidence(t *testing.T) {
	for _, tc := range []struct {
		name       string
		final      http.Header
		interim    []http.Header
		want       string
		incomplete bool
	}{
		{"interim only", http.Header{"Location": {"/Act/A"}}, []http.Header{{"x-amzn-waf-action": {" challenge "}, "Location": {"/Act/B"}, "Set-Cookie": {"secret"}}}, "challenge", false},
		{"final only", http.Header{"X-Amzn-Waf-Action": {"captcha"}}, []http.Header{{"Location": {"/Act/B"}}}, "captcha", false},
		{"oversized", nil, []http.Header{{"X-Amzn-Waf-Action": {strings.Repeat("x", 2049)}}}, "redacted", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := makeResponseEvidence(tc.final, tc.interim, nil)
			if !slices.Equal(got.WAFActions, []string{tc.want}) || got.Headers["x-amzn-waf-action"] != "" || got.Incomplete != tc.incomplete || got.Headers["location"] == "/Act/B" {
				t.Fatalf("evidence=%+v", got)
			}
			raw, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(raw, []byte("secret")) {
				t.Fatal("interim secret retained")
			}
		})
	}
}

func TestManifest_MultipleKnownWAFActions(t *testing.T) {
	got := makeResponseEvidence(http.Header{"X-Amzn-Waf-Action": {"captcha"}}, []http.Header{{"X-Amzn-Waf-Action": {"challenge"}}}, nil)
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.WAFActions, []string{"challenge", "captcha"}) || got.Headers["x-amzn-waf-action"] != "" {
		t.Fatalf("known WAF actions lost or out of order: %s", raw)
	}
	mixed := makeResponseEvidence(http.Header{"X-Amzn-Waf-Action": {"captcha"}}, []http.Header{{"X-Amzn-Waf-Action": {" challenge ", "unknown"}}, {"X-Amzn-Waf-Action": {""}}}, http.Header{"X-Amzn-Waf-Action": {strings.Repeat(" ", 2049) + "challenge"}})
	if !slices.Equal(mixed.WAFActions, []string{"challenge", "redacted", "redacted", "redacted", "captcha"}) || !mixed.Incomplete {
		t.Fatalf("mixed WAF evidence %+v", mixed)
	}
}

func TestManifest_Location(t *testing.T) {
	const origin = "https://sso.agc.gov.sg"
	tests := []struct {
		name     string
		values   []string
		want     string
		redacted bool
	}{
		{"relative", []string{"/Act/A"}, "/Act/A", false}, {"absolute", []string{origin + "/Act/A"}, origin + "/Act/A", false},
		{"foreign", []string{"https://evil.example/Act/A"}, "", true}, {"duplicate", []string{"/Act/A", "/Act/B"}, "", true}, {"encoded", []string{"/Act/A%2FB"}, "", true}, {"token", []string{"/Act/A?token=secret"}, "", true}, {"oversized", []string{"/Act/" + strings.Repeat("x", 3000)}, "", true}, {"scheme-relative", []string{"//sso.agc.gov.sg/Act/A"}, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := makeHeaderEvidence(http.Header{"Location": tc.values})
			if tc.redacted {
				if !got.Incomplete || got.Headers["location"] != "redacted" || len(got.LocationLengths) != len(tc.values) {
					t.Fatalf("evidence %+v", got)
				}
				for i, v := range tc.values {
					if got.LocationLengths[i] != len(v) {
						t.Fatalf("lengths %v", got.LocationLengths)
					}
				}
				raw, _ := json.Marshal(got)
				var manifest bytes.Buffer
				if err := writeManifestEvidence(&manifest, manifestLine{}, http.Header{"Location": tc.values}); err != nil {
					t.Fatal(err)
				}
				raw = append(raw, manifest.Bytes()...)
				for _, v := range tc.values {
					if bytes.Contains(raw, []byte(v)) {
						t.Fatalf("leaked rejected location")
					}
				}
			} else if got.Headers["location"] != tc.want || got.Incomplete {
				t.Fatalf("evidence %+v", got)
			}
		})
	}
}

func TestManifest_WAFAndUnsafeValues(t *testing.T) {
	for _, tc := range []struct {
		value, want string
		incomplete  bool
	}{
		{" challenge\t", "challenge", false}, {"captcha", "captcha", false}, {"", "redacted", false}, {"unknown", "redacted", false}, {strings.Repeat("x", 2049), "redacted", true},
	} {
		got := makeHeaderEvidence(http.Header{"X-Amzn-Waf-Action": {tc.value}})
		if !slices.Equal(got.WAFActions, []string{tc.want}) || got.Headers["x-amzn-waf-action"] != "" || got.Incomplete != tc.incomplete {
			t.Errorf("evidence %+v", got)
		}
	}
	got := makeHeaderEvidence(http.Header{"Content-Type": {"invalid"}, "Content-Length": {"-1"}, "Date": {"nonsense"}, "ETag": {"abc"}, "Retry-After": {"overflow"}, "Cache-Control": {"bad\nvalue"}})
	if !got.Incomplete || len(got.Headers) != 0 {
		t.Fatalf("unsafe metadata retained: %+v", got)
	}
}

func TestManifest_SafeHeaders(t *testing.T) {
	raw := http.Header{"Content-Type": {"text/html; charset=utf-8"}, "Content-Length": {"23"}, "X-Amzn-Waf-Action": {" unknown-secret "}, "Set-Cookie": {"secret-cookie"}, "Server": {"secret-server"}, "Etag": {strings.Repeat("x", 2049)}}
	got := makeHeaderEvidence(raw)
	if got.Headers["content-type"] != "text/html; charset=utf-8" || got.Headers["content-length"] != "23" || !slices.Equal(got.WAFActions, []string{"redacted"}) || got.Headers["x-amzn-waf-action"] != "" || !got.Incomplete {
		t.Fatalf("evidence %+v", got)
	}
	encoded, _ := json.Marshal(got)
	for _, secret := range []string{"unknown-secret", "secret-cookie", "secret-server", strings.Repeat("x", 128)} {
		if bytes.Contains(encoded, []byte(secret)) {
			t.Fatal("unsafe value retained")
		}
	}
}
