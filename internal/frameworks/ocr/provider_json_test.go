package ocr

import "testing"

func TestProviderJSON_RejectsAmbiguousFields(t *testing.T) {
	cases := []struct {
		name, data string
		target     any
	}{
		{"vision text case", `{"responses":[{"fullTextAnnotation":{"text":"a","TEXT":"b"}}]}`, &struct {
			Responses []struct {
				FullTextAnnotation struct {
					Text string `json:"text"`
				} `json:"fullTextAnnotation"`
			} `json:"responses"`
		}{}},
		{"message stop case", `{"stop_reason":"refusal","STOP_REASON":"end_turn"}`, &struct {
			StopReason string `json:"stop_reason"`
		}{}},
		{"duplicate usage", `{"usage":{"input_tokens":1,"input_tokens":2,"output_tokens":1}}`, &struct {
			Usage struct {
				Input  int `json:"input_tokens"`
				Output int `json:"output_tokens"`
			} `json:"usage"`
		}{}},
		{"null response", `{"responses":[null]}`, &struct {
			Responses []struct {
				Text string `json:"text"`
			} `json:"responses"`
		}{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := decodeProviderJSON([]byte(c.data), c.target); err == nil {
				t.Fatal("accepted ambiguous provider JSON")
			}
		})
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
