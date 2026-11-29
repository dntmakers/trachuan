package registry

import (
	"os"
	"strings"
	"testing"
)

func TestOCRTerms_RefusesNonProviderDomains(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := Parse(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	for id, term := range reg.OCRProviderTerms {
		hosts := []string{"https://unrelated.example/terms"}
		if term.Provider == "google-vision" {
			hosts = append(hosts, "https://sites.google.com/terms")
		} else {
			hosts = append(hosts, "https://other.claude.com/terms")
		}
		for _, host := range hosts {
			term.TermsURLs = []string{host}
			if err := ValidateOCRTerms(map[string]OCRTerms{id + "-new": term}); err == nil {
				t.Errorf("accepted unrelated terms host for %s", term.Provider)
			}
		}
	}
}

func TestCaptureRegistry_RejectsMalformedTermsShape(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ old, replacement string }{
		{"    review_until: '2027-02-28'\n", ""},
		{"    review_until: '2027-02-28'", "    review_until: null"},
		{"    operations:\n      - {origin: 'https://vision.googleapis.com', method: POST, path: '/v1/images:annotate'}", "    operations: null"},
	} {
		input := strings.Replace(string(data), tc.old, tc.replacement, 1)
		if input == string(data) {
			t.Fatalf("fixture missing %s", tc.old)
		}
		if _, err := ParseForCapture(strings.NewReader(input), nil); err == nil {
			t.Errorf("accepted malformed shape: %q", tc.replacement)
		}
	}
}

func TestOCRTerms_RegistryRecords(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := Parse(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.OCRProviderTerms) != 3 {
		t.Fatalf("got %d terms records, want 3", len(reg.OCRProviderTerms))
	}
	for _, tc := range []struct{ old, replacement string }{
		{"Inline verified page JPEGs, paired Vision text", "Changed page JPEGs, paired Vision text"},
		{"training_use: none", "training_use: allowed"},
		{"payload: Inline page JPEG images.", "payload: Different content."},
		{"review_until: '2027-02-28'", "review_until: invalid"},
		{"review_until: '2027-02-28'", "review_until: '2099-02-28'"},
		{"account_profile: google-vision-trachuan", "account_profile: unknown"},
	} {
		changed := strings.Replace(string(data), tc.old, tc.replacement, 1)
		if changed == string(data) {
			t.Fatalf("missing fixture %q", tc.old)
		}
		if _, err := Parse(strings.NewReader(changed)); err == nil {
			t.Errorf("accepted %s", tc.replacement)
		}
	}
}

func TestValidateOCRTerms_OpenAI(t *testing.T) {
	terms := OCRTerms{Provider: "openai", AccountProfile: "openai-frameworks-standard", Payload: "inline", TrainingUse: "none", Retention: "standard", Exceptions: "abuse", TermsURLs: []string{"https://developers.openai.com/api/docs/guides/your-data"}, ReadOn: "2026-11-29", ApprovedOn: "2026-11-29", ReviewUntil: "2027-02-28", Operations: []OCROperation{{"https://api.openai.com", "POST", "/v1/responses"}, {"https://api.openai.com", "POST", "/v1/responses/input_tokens"}, {"https://api.openai.com", "GET", "/v1/models/gpt-6-astra"}}}
	if err := ValidateOCRTerms(map[string]OCRTerms{"openai-test": terms}); err != nil {
		t.Fatal(err)
	}
	terms.Operations[2].Path = "/v1/models/other"
	if err := ValidateOCRTerms(map[string]OCRTerms{"openai-test": terms}); err == nil {
		t.Fatal("accepted unexpected operation")
	}
}
