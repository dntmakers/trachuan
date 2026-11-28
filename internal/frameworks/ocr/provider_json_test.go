package ocr

import "testing"

func TestProviderJSON_RejectsAmbiguousFields(t *testing.T) {
	cases := []struct{ name, data string }{
		{"vision text case", `{"responses":[{"fullTextAnnotation":{"text":"a","TEXT":"b"}}]}`},
		{"message stop case", `{"stop_reason":"refusal","STOP_REASON":"end_turn"}`},
		{"duplicate usage", `{"usage":{"input_tokens":1,"input_tokens":2,"output_tokens":1}}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tree, err := parseProviderJSON([]byte(c.data), visionProvider)
			if err == nil && tree.valid {
				t.Fatal("accepted ambiguous provider JSON")
			}
		})
	}
	tree, err := parseProviderJSON([]byte(`{"responses":[null]}`), visionProvider)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := visionText(tree); err == nil {
		t.Fatal("accepted null Vision response")
	}
}

func TestProviderJSON_RejectsAmbiguousMessageAndUsage(t *testing.T) {
	message := `{"stop_reason":"refusal","STOP_REASON":"end_turn","content":[{"type":"text","text":"{\"coverage\":[{\"page\":1}],\"findings\":[]}"}]}`
	if err := validateMessagePages([]byte(message)); err == nil {
		t.Fatal("accepted ambiguous stop reason")
	}
	usage := `{"usage":{"input_tokens":1,"input_tokens":2,"output_tokens":1}}`
	if _, err := parseClaudeUsage([]byte(usage)); err == nil {
		t.Fatal("accepted duplicate usage")
	}
}
