package ocr

import (
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestPrepareCheckerKeys_AgentUsesOnlyAPIFallbacks(t *testing.T) {
	agent := registry.OCRChecker{CheckerRecipe: agentRecipeID, CheckerTerms: agentTermsID}
	claude := registry.OCRChecker{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}
	openai := registry.OCRChecker{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID}
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "code", Version: "1", OCR: &registry.OCR{SchemaVersion: 2, Checkers: []registry.OCRChecker{agent}}}}, OCRProviderTerms: map[string]registry.OCRTerms{claudeTermsID: {}, openAITermsID: {}}}
	cap := registry.OCRCap{Code: "code", Version: "1"}
	_, err := prepareCheckerKeys(reg, cap, strings.Repeat("a", 64))
	if err == nil || !strings.Contains(err.Error(), "agent-export") || !strings.Contains(err.Error(), "agent-import") {
		t.Fatalf("missing agent command guidance: %v", err)
	}
	reg.Frameworks[0].OCR.Checkers = []registry.OCRChecker{openai, agent, claude}
	keys, err := prepareCheckerKeys(reg, cap, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	_, openaiDigest, err := encodeOpenAICheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	_, claudeDigest, err := encodeCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0].Recipe != openaiDigest || keys[1].Recipe != claudeDigest {
		t.Fatalf("fallback order: %+v", keys)
	}
}
