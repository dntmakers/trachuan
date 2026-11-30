package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestFrameworkOCRActivate_PrintsMeasurements(t *testing.T) {
	var out, errout bytes.Buffer
	result := ocr.OpenAIActivationResult{SHA256: strings.Repeat("a", 64), Model: "synthetic-model", Detail: "high", Width: 1654, Height: 2339, ImageTokenDelta: 100, FramingInputTokens: 500, TextAddedBytes: 200, TextBaselineInputTokens: 500, TextSampleInputTokens: 550}
	activate := func(_ context.Context, work string, _ *registry.Registry, code, version, key string) (ocr.OpenAIActivationResult, error) {
		if work != "work" || code != "code" || version != "version" || key != "synthetic-key" {
			t.Fatal("wrong activation arguments")
		}
		return result, nil
	}
	code := executeFrameworkOCRActivate(context.Background(), "work", &registry.Registry{}, []string{"code", "version"}, "synthetic-key", &out, &errout, activate)
	expected := "model: synthetic-model\ndetail: high\npixels: 1654 x 2339\nimage token delta: 100\nsmall print: clean\nframing input tokens: 500\ntext added bytes: 200\ntext baseline input tokens: 500\ntext sample input tokens: 550\nactivation sha256: " + strings.Repeat("a", 64) + "\n"
	if code != 0 || out.String() != expected || errout.Len() != 0 {
		t.Fatalf("status=%d out=%q err=%q", code, out.String(), errout.String())
	}
}
