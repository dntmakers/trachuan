package ocr

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestActivateOpenAI(t *testing.T) {
	requireOCRFS(t)
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Parse(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                   string
		wrongOK                bool
		image, framing, sample int
		writes                 bool
		finding                bool
		missing                string
		ok                     bool
	}{
		{name: "success", image: 200, framing: 100, sample: 200, ok: true},
		{name: "wrong project accepted", wrongOK: true, image: 200, framing: 100, sample: 200},
		{name: "image allowance", image: 5000, framing: 100, sample: 200},
		{name: "image nonpositive", image: 100, framing: 100, sample: 200},
		{name: "cache write", image: 200, framing: 100, sample: 200, writes: true},
		{name: "text nonpositive", image: 200, framing: 100, sample: 100},
		{name: "text ratio", image: 200, framing: 100, sample: 100000},
		{name: "finding", image: 200, framing: 100, sample: 200, finding: true},
		{name: "missing key", missing: "key"},
		{name: "missing profile", missing: "profile"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Chmod(root, 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.Mkdir(filepath.Join(root, "ocr"), 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(root, "ocr", "marker"), []byte("PRIVATE-VISION-MARKER"), 0600); err != nil {
				t.Fatal(err)
			}
			calls, posts := 0, 0
			client := &Client{terms: reg.OCRProviderTerms, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, profiles: func() (map[string]Profile, error) {
				p := map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "c", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}
				if tc.missing == "profile" {
					delete(p, "openai-frameworks-standard")
				}
				return p, nil
			}, credentials: func() ([]byte, error) {
				return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
			}}
			client.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				status := 200
				body := `{"id":"gpt-6-astra"}`
				h := http.Header{"Openai-Organization": []string{"org"}, "Openai-Project": []string{"project"}}
				if r.Method == http.MethodGet {
					if r.Body != nil || (calls == 1 && r.Header.Get("OpenAI-Project") != "project") || (calls == 2 && (r.Header.Get("OpenAI-Project") == "project" || r.Header.Get("OpenAI-Project") == "")) {
						t.Fatal("invalid identity request")
					}
					if calls == 2 && !tc.wrongOK {
						status = 403
					}
				} else {
					posts++
					data, e := io.ReadAll(r.Body)
					if e != nil {
						t.Fatal(e)
					}
					if strings.Contains(string(data), "PRIVATE-VISION-MARKER") {
						t.Fatal("private content sent")
					}
					var request struct {
						MaxOutputTokens int `json:"max_output_tokens"`
						Input           []struct {
							Content []openaiContent `json:"content"`
						} `json:"input"`
					}
					if json.Unmarshal(data, &request) != nil || len(request.Input) != 2 || (posts <= 5 && request.MaxOutputTokens != 16) || (posts == 6 && request.MaxOutputTokens != 32000) {
						t.Fatal("invalid activation request")
					}
					if (posts == 3 || posts == 4 || posts == 5) && len(request.Input[1].Content) != 4 {
						t.Fatal("invalid activation page count")
					}
					input := 100
					switch posts {
					case 2:
						input = tc.image
					case 3, 4:
						input = tc.framing
					case 5:
						input = tc.sample
					}
					payload := `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`
					if tc.finding {
						payload = `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"extra_text","ocr":"BỘ","pdf":"","note":"","affects_structure":"no"}]}`
					}
					text, _ := json.Marshal(payload)
					writes := 0
					if tc.writes && posts == 3 {
						writes = 1
					}
					body = fmt.Sprintf(`{"status":"completed","model":"gpt-6-astra","service_tier":"default","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":%s}]}],"usage":{"input_tokens":%d,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":%d,"cache_write_tokens_details":{"ttl_30m_tokens":%d,"ttl_12h_tokens":0}},"output_tokens":1,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":%d}}`, text, input, writes, writes, input+1)
				}
				return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}
			key := "synthetic"
			if tc.missing == "key" {
				key = ""
			}
			result, err := client.ActivateOpenAI(context.Background(), root, 2, key)
			if (err == nil) != tc.ok {
				t.Fatalf("result=%+v err=%v calls=%d", result, err, calls)
			}
			if tc.missing != "" && calls != 0 {
				t.Fatalf("sent %d requests", calls)
			}
			if tc.ok {
				a, e := readOpenAIActivation(root, result.SHA256)
				if e != nil {
					t.Fatal(e)
				}
				if _, _, e = openAIPinnedAdmission(a, 2, 0); e != nil {
					t.Fatal(e)
				}
				if result.ImageTokenDelta != 100 || a.FramingInputTokens != 100 {
					t.Fatalf("result=%+v record=%+v", result, a)
				}
			} else if _, e := os.Stat(filepath.Join(root, "ocr", "activation")); !os.IsNotExist(e) {
				t.Fatalf("activation published: %v", e)
			}
		})
	}
}
