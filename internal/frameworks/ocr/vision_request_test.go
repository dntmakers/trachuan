package ocr

import "testing"

func TestVisionRequest_OnlyOneImageAndFeature(t *testing.T) {
	good := `{"requests":[{"image":{"content":"eA=="},"features":[{"type":"DOCUMENT_TEXT_DETECTION","model":"builtin/latest"}],"imageContext":{"languageHints":["vi"]}}]}`
	if _, err := validateVisionRequest([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"requests":[{"image":{"content":"eA=="},"features":[{"type":"DOCUMENT_TEXT_DETECTION","model":"builtin/latest"},{"type":"TEXT_DETECTION","model":"builtin/latest"}],"imageContext":{"languageHints":["vi"]}}]}`,
		`{"requests":[{},{}]}`,
	} {
		if _, err := validateVisionRequest([]byte(bad)); err == nil {
			t.Fatal("accepted multiple billable units")
		}
	}
}
