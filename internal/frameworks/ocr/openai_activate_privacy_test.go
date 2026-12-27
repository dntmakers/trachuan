package ocr

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestActivateOpenAI_LeavesVerifiedVisionAndLedgerPrivate(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	marker := "PRIVATE-VISION-MARKER"
	images := prepareVisionImages(t)
	for i := range images {
		images[i] = append(images[i], []byte(marker)...)
	}
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		_, err := io.Copy(io.Discard, r.Body)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"responses":[{"fullTextAnnotation":{"text":"PRIVATE-VISION-MARKER"}}]}`)), Request: r}, nil
	})
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 0, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
		t.Fatalf("prepare: %v", err)
	}
	l, err := openLedgerState(context.Background(), managed, work, func() time.Time { return *now }, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if err = verifyVisionBundle(l, filepath.Base(onlyVisionBundle(t, work)), reg.OCRProviderTerms); err != nil {
		t.Fatal(err)
	}
	ledgerPath := filepath.Join(work, "ocr", "ledger.jsonl")
	before, err := os.ReadFile(ledgerPath)
	if err != nil {
		t.Fatal(err)
	}
	client.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
	}
	var tiny bytes.Buffer
	if err = jpeg.Encode(&tiny, image.NewRGBA(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	calls, posts := 0, 0
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		body := `{"id":"gpt-6-astra"}`
		status := 200
		if r.Method == http.MethodGet {
			if calls == 2 {
				status = 403
			}
		} else {
			posts++
			data, e := io.ReadAll(r.Body)
			if e != nil {
				t.Fatal(e)
			}
			var request struct {
				Input []struct {
					Content []openaiContent `json:"content"`
				} `json:"input"`
			}
			if json.Unmarshal(data, &request) != nil || len(request.Input) != 2 {
				t.Fatal("bad request")
			}
			for i, item := range request.Input[1].Content {
				if item.Text != nil {
					expected := "x"
					if posts == 5 {
						runes := []rune(activationSample)
						page := i / 2
						expected += string(runes[len(runes)*page/2 : len(runes)*(page+1)/2])
					}
					if posts == 6 {
						expected = activationSmallText
					}
					if *item.Text != expected {
						t.Fatal("unexpected text sent")
					}
				}
				if item.ImageURL != "" {
					imageData, e := base64.StdEncoding.DecodeString(strings.TrimPrefix(item.ImageURL, "data:image/jpeg;base64,"))
					expectedImage := tiny.Bytes()
					if posts == 2 || posts == 6 {
						expectedImage = activationSmallImage
					}
					if e != nil || !bytes.Equal(imageData, expectedImage) {
						t.Fatal("Vision image sent")
					}
				}
			}
			input := 100
			if posts == 2 || posts == 5 {
				input = 200
			}
			payload := `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[]}`
			text, _ := json.Marshal(payload)
			body = fmt.Sprintf(`{"status":"completed","model":"gpt-6-astra","service_tier":"default","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":%s}]}],"usage":{"input_tokens":%d,"input_tokens_details":{"cached_tokens":0,"cache_write_tokens":0},"output_tokens":1,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":%d}}`, text, input, input+1)
		}
		h := http.Header{"Openai-Organization": []string{"org"}, "Openai-Project": []string{"project"}}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	if !client.requireAudit {
		t.Fatal("original client is not audited")
	}
	reg.Frameworks[0].OCR = &registry.OCR{Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID}
	if _, err = activateOpenAIEdition(context.Background(), l, reg, cap.Code, cap.Version, "synthetic", client); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(ledgerPath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("ledger changed: %v", err)
	}
}
