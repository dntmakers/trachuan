package source

import (
	"encoding/json"
	"testing"
)

func TestCorrectionEvidenceJSON(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		want    string
		invalid bool
	}{
		{"partial mapping", `{}`, `{"quote":""}`, false},
		{"external mapping", `{"url":"https://example.org","quote":"text"}`, `{"url":"https://example.org","quote":"text"}`, false},
		{"sequence", `[{"fields":["eff_to"],"quote":"end"},{"fields":["eff_from"],"anchor":"a","quote":"start"}]`, `[{"fields":["eff_from"],"anchor":"a","quote":"start"},{"fields":["eff_to"],"quote":"end"}]`, false},
		{"field ordering", `[{"fields":["hold","status_class","eff_to"],"url":"https://example.org","quote":"x"}]`, `[{"fields":["status_class","eff_to","hold"],"url":"https://example.org","quote":"x"}]`, false},
		{"empty sequence", `[]`, `[]`, false},
		{"null", `null`, "", true},
		{"null group", `[null]`, "", true},
		{"null fields", `[{"fields":null}]`, "", true},
		{"null field name", `[{"fields":[null]}]`, "", true},
		{"missing fields", `[{"quote":"x"}]`, "", true},
		{"unknown group field", `[{"fields":[],"extra":1}]`, "", true},
		{"duplicate", `{"quote":"a","quote":"b"}`, "", true},
		{"unknown", `{"other":"x"}`, "", true},
		{"trailing", `{} {}`, "", true},
		{"wrapper", `{"sequence":[]}`, "", true},
		{"nested duplicate", `[{"fields":["eff_to"],"quote":"a","quote":"b"}]`, "", true},
		{"null field", `{"quote":null}`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var evidence CorrectionEvidence
			err := json.Unmarshal([]byte(tc.input), &evidence)
			if tc.invalid {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(evidence)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}
