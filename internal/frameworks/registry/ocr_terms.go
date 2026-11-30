package registry

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type OCROperation struct {
	Origin string `yaml:"origin"`
	Method string `yaml:"method"`
	Path   string `yaml:"path"`
}

type OCRTerms struct {
	Provider       string         `yaml:"provider"`
	Operations     []OCROperation `yaml:"operations"`
	AccountProfile string         `yaml:"account_profile"`
	Payload        string         `yaml:"payload"`
	TrainingUse    string         `yaml:"training_use"`
	Retention      string         `yaml:"retention"`
	Exceptions     string         `yaml:"exceptions"`
	TermsURLs      []string       `yaml:"terms_urls"`
	ReadOn         string         `yaml:"read_on"`
	ApprovedOn     string         `yaml:"approved_on"`
	ReviewUntil    string         `yaml:"review_until"`
}

func providerHost(provider, host string) bool {
	switch provider {
	case "google-vision":
		switch strings.ToLower(host) {
		case "docs.cloud.google.com", "cloud.google.com", "vision.googleapis.com":
			return true
		}
	case "openai":
		switch strings.ToLower(host) {
		case "openai.com", "www.openai.com", "platform.openai.com", "developers.openai.com", "api.openai.com":
			return true
		}
	case "coding-agents":
		return strings.EqualFold(host, "help.openai.com")
	case "claude":
		switch strings.ToLower(host) {
		case "www.anthropic.com", "anthropic.com", "platform.claude.com", "privacy.claude.com":
			return true
		}
	}
	return false
}

func ValidateOCRTerms(records map[string]OCRTerms) error {
	for id, record := range records {
		fingerprints := map[string]string{
			"google-vision-2026-11-28":       "f3ce7ab0eec6d297e550e85412f24888247c16872fc5ca637a4a3290e6f32ef7",
			"claude-commercial-2026-11-28":   "4a696e696212194253cdff0065c927384b5f04a02736b8839c9310ad79cc1608",
			"openai-api-standard-2026-11-29": "2f2a84a3bb44763e2da16331a8495dc7d08ad38728c3d6d8ebffb8238e4a26c6",
			"coding-agents-2026-11-30":       "5fb52584076a4c612d6232da3c9ce63613dc2f80122e9deb4abdb5b87e2e33fd",
			"coding-agents-2026-12-01":       "e3edd7d6d4fab16c9b7279e4dcb21c5649fd8b3d2a4fbf0f720c56372cb4901c",
		}
		if expected, ok := fingerprints[id]; ok {
			data, err := json.Marshal(record)
			if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != expected {
				return fmt.Errorf("modified approved OCR terms %q", id)
			}
		}
		if !codePattern.MatchString(id) || record.TrainingUse != "none" || strings.TrimSpace(record.Payload) == "" || strings.TrimSpace(record.Retention) == "" || strings.TrimSpace(record.Exceptions) == "" || len(record.TermsURLs) == 0 {
			return fmt.Errorf("invalid OCR terms %q", id)
		}
		dates := make([]time.Time, 3)
		for i, value := range []string{record.ReadOn, record.ApprovedOn, record.ReviewUntil} {
			date, err := time.Parse("2006-01-02", value)
			if err != nil {
				return fmt.Errorf("invalid OCR terms date %q", id)
			}
			dates[i] = date
		}
		if dates[1].Before(dates[0]) || dates[2].Before(dates[1]) {
			return fmt.Errorf("invalid OCR terms dates %q", id)
		}
		for _, raw := range record.TermsURLs {
			u, err := url.Parse(raw)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || (u.Port() != "" && u.Port() != "443") || !providerHost(record.Provider, u.Hostname()) {
				return fmt.Errorf("invalid OCR terms URL %q", id)
			}
		}
		var expected []OCROperation
		switch record.Provider {
		case "google-vision":
			if record.AccountProfile != "google-vision-trachuan" {
				return fmt.Errorf("unknown OCR account profile")
			}
			expected = []OCROperation{{"https://vision.googleapis.com", "POST", "/v1/images:annotate"}}
		case "openai":
			if record.AccountProfile != "openai-frameworks-standard" {
				return fmt.Errorf("unknown OCR account profile")
			}
			expected = []OCROperation{{"https://api.openai.com", "POST", "/v1/responses"}, {"https://api.openai.com", "POST", "/v1/responses/input_tokens"}, {"https://api.openai.com", "GET", "/v1/models/gpt-6-astra"}}
		case "coding-agents":
			if record.AccountProfile != "coding-agents-chatgpt" || record.Operations == nil {
				return fmt.Errorf("invalid coding agents account or operations")
			}
		case "claude":
			if record.AccountProfile != "claude-commercial-standard" {
				return fmt.Errorf("unknown OCR account profile")
			}
			expected = []OCROperation{{"https://api.anthropic.com", "POST", "/v1/messages"}, {"https://api.anthropic.com", "POST", "/v1/messages/count_tokens"}}
		default:
			return fmt.Errorf("unknown OCR provider")
		}
		if len(record.Operations) != len(expected) {
			return fmt.Errorf("invalid OCR operations %q", id)
		}
		seen := map[OCROperation]bool{}
		for _, op := range record.Operations {
			valid := false
			for _, want := range expected {
				if op == want {
					valid = true
				}
			}
			if !valid || seen[op] {
				return fmt.Errorf("invalid OCR operation %q", id)
			}
			seen[op] = true
		}
	}
	return nil
}
