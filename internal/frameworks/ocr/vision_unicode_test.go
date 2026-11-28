package ocr

import "testing"

func TestVisionJSON_RejectsDuplicateFields(t *testing.T) {
	if err := validateVisionResponseJSON([]byte(`{"responses":[{"fullTextAnnotation":{"text":"one","text":"two"}}]}`)); err == nil {
		t.Fatal("accepted duplicate Vision text")
	}
}

func TestVisionJSON_RejectsUnpairedSurrogates(t *testing.T) {
	for _, raw := range []string{`{"x":"\ud800"}`, `{"x":"\udc00"}`, `{"x":"\ud800A"}`} {
		if validJSONUnicode([]byte(raw)) {
			t.Errorf("accepted invalid Unicode: %s", raw)
		}
	}
	paired := `{"x":"\u` + `d83d\u` + `de00"}`
	for _, raw := range []string{paired, `{"x":"\\ud800"}`, `{"x":"Việt"}`} {
		if !validJSONUnicode([]byte(raw)) {
			t.Errorf("rejected valid Unicode: %s", raw)
		}
	}
}
