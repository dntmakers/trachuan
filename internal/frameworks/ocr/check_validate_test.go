package ocr

import (
	"encoding/json"
	"testing"
)

func testMessage(t *testing.T, payload string) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"stop_reason": "end_turn", "content": []any{map[string]any{"type": "text", "text": payload}}})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestValidateCheck_ClosedCoverageAndQuotes(t *testing.T) {
	pages := []Page{{Image: []byte("page1"), Text: "Điều một nghĩa vụ"}, {Image: []byte("page2"), Text: "Điều hai"}}
	clean := `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false},{"page":2,"readable":true,"missing_text":false}],"findings":[]}`
	result, err := validateCheckResponse(testMessage(t, clean), pages)
	if err != nil || result.Verdict != "clean" {
		t.Fatalf("result=%+v error=%v", result, err)
	}
	for _, raw := range []string{
		`{"wrong_document":false,"wrong_document":false,"coverage":[],"findings":[]}`,
		`{"wrong_document":false,"extra":true,"coverage":[],"findings":[]}`,
		`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false},{"page":1,"readable":true,"missing_text":false}],"findings":[]}`,
		`{"wrong_document":false,"coverage":[{"page":1,"readable":false,"missing_text":false},{"page":2,"readable":true,"missing_text":false}],"findings":[]}`,
		`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":true},{"page":2,"readable":true,"missing_text":false}],"findings":[]}`,
		`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false},{"page":2,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"missing_text","ocr":"","pdf":"thiếu","note":"x","affects_structure":"no"}]}`,
		`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false},{"page":2,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"article_label","ocr":"Điều hai","pdf":"Điều ba","note":"x","affects_structure":"not_applicable"}]}`,
		`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false},{"page":2,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"extra_text","ocr":"nghĩa vụ","pdf":"","note":"x","affects_structure":"maybe"}]}`,
	} {
		if _, validateErr := validateCheckResponse(testMessage(t, raw), pages); validateErr == nil {
			t.Errorf("accepted invalid checker result %s", raw)
		}
	}
	missing := `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":true},{"page":2,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"missing_text","ocr":"","pdf":"thiếu","note":"x","affects_structure":"uncertain"}]}`
	result, err = validateCheckResponse(testMessage(t, missing), pages)
	if err != nil || result.Verdict != "rejected" {
		t.Fatalf("missing result=%+v error=%v", result, err)
	}
}

func TestValidateCheck_QuoteRequiresSameUnicodeForm(t *testing.T) {
	payload := `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"extra_text","ocr":"é","pdf":"","note":"","affects_structure":"no"}]}`
	if _, err := validateCheckResponse(testMessage(t, payload), []Page{{Image: []byte("image"), Text: "é"}}); err == nil {
		t.Fatal("accepted quote absent from page")
	}
}

func TestCheckerRejectsInvalidPageText(t *testing.T) {
	pages := []Page{{Image: []byte("image"), Text: string([]byte{0xff})}}
	if _, err := pageSetHash(pages); err == nil {
		t.Error("hashed invalid UTF-8")
	}
	if _, err := claudeBody(pages, true); err == nil {
		t.Error("built request with invalid UTF-8")
	}
}

func TestProviderFieldsRejectCaseVariants(t *testing.T) {
	if _, err := parseClaudeUsage([]byte(`{"Usage":{"input_tokens":1,"output_tokens":1}}`)); err == nil {
		t.Error("accepted case variant of usage")
	}
	if _, err := parseClaudeUsage([]byte(`{"usage":{"INPUT_TOKENS":1,"output_tokens":1}}`)); err == nil {
		t.Error("accepted case variant of input tokens")
	}
	if _, err := checkerText([]byte(`{"STOP_REASON":"end_turn","content":[{"type":"text","text":"{}"}]}`)); err == nil {
		t.Error("accepted case variant of stop reason")
	}
}

func TestValidateCheck_DuplicateFindingsRejected(t *testing.T) {
	pages := []Page{{Text: "alpha"}}
	raw := []byte(`{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false}],"findings":[{"page":1,"kind":"article_label","ocr":"alpha","pdf":"beta","note":"n","affects_structure":"not_applicable"},{"page":1,"kind":"article_label","ocr":"alpha","pdf":"beta","note":"n","affects_structure":"not_applicable"}]}`)
	if _, err := validateCheckPayload(raw, pages); err == nil {
		t.Error("accepted duplicate new findings")
	}
	result := validatedCheck{Coverage: []checkCoverage{{Page: 1, Readable: true}}, Findings: []checkFinding{{Page: 1, Kind: "article_label", OCR: "alpha", PDF: "beta", Note: "n", AffectsStructure: "not_applicable"}, {Page: 1, Kind: "article_label", OCR: "alpha", PDF: "beta", Note: "n", AffectsStructure: "not_applicable"}}, Verdict: "flagged"}
	if err := validateStoredCheck(result, pages); err == nil {
		t.Error("accepted duplicate stored findings")
	}
}
