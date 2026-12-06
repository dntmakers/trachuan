package fetch

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/releasechanges"
)

func TestReadComponentBody_NestingLimit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		arrays  int
		limited bool
	}{{"at limit", 63, false}, {"one over", 64, true}} {
		t.Run(tc.name, func(t *testing.T) {
			data := `{"x":` + strings.Repeat("[", tc.arrays) + `0` + strings.Repeat("]", tc.arrays) + `}`
			digest := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
			_, err := decodeComponentBody([]byte(data), "vn:vbpl:1", strings.Repeat("a", 64), digest)
			if err == nil || strings.Contains(err.Error(), "nesting limit") != tc.limited {
				t.Fatalf("limited=%v err=%v", tc.limited, err)
			}
		})
	}
}

func TestReadComponentBody_ClosedCanonicalRecord(t *testing.T) {
	hash := strings.Repeat("a", 64)
	body := `{"detector_inputs":{"ocr_check":{"state":"not_selected"},"tree_transcription":{"state":"no_pair"},"version":1},"gaps":[],"inputs":{"candidates":[],"members":[],"mismatch":null,"ocr":null,"waiver":null},"key":"vn:vbpl:1","locators":{},"provisions":[],"recipe_sha256":"` + hash + `","text_complete":false,"text_source":"none","version":1}`
	for _, tc := range []struct {
		name, data, key, recipe string
		valid                   bool
	}{
		{"valid", body, "vn:vbpl:1", hash, true},
		{"whitespace", body + "\n", "vn:vbpl:1", hash, false},
		{"wrong key", body, "vn:vbpl:2", hash, false},
		{"wrong recipe", body, "vn:vbpl:1", strings.Repeat("b", 64), false},
		{"unknown", strings.Replace(body, `"version":1}`, `"extra":0,"version":1}`, 1), "vn:vbpl:1", hash, false},
		{"null array", strings.Replace(body, `"provisions":[]`, `"provisions":null`, 1), "vn:vbpl:1", hash, false},
		{"null nested digest", strings.Replace(body, `"ocr":null`, `"ocr":{"check_sha256":null,"engine":"e","text_sha256":"`+hash+`"}`, 1), "vn:vbpl:1", hash, false},
		{"source without nodes", strings.Replace(body, `"text_source":"none"`, `"text_source":"source_tree"`, 1), "vn:vbpl:1", hash, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sum := fmt.Sprintf("%x", sha256.Sum256([]byte(tc.data)))
			_, err := decodeComponentBody([]byte(tc.data), tc.key, tc.recipe, sum)
			if (err == nil) != tc.valid {
				t.Fatalf("valid = %v, error = %v", tc.valid, err)
			}
		})
	}
}

func TestReadComponentBody_NestedShapes(t *testing.T) {
	hash := strings.Repeat("a", 64)
	node := `{"heading":"","kind":"dieu","label":"Điều 1","node_id":"n1","ordinal":1,"parent_node_id":null,"path":"dieu-1","text":"text"}`
	base := `{"detector_inputs":{"ocr_check":{"state":"not_selected"},"tree_transcription":{"state":"no_pair"},"version":1},"gaps":[{"Cause":"","Detail":"","Endpoint":"","EvidenceRef":"","HTTPStatus":null,"Kind":"table_text","Origin":"","Source":""}],"inputs":{"candidates":[],"members":[{"content_sha256":"` + hash + `","fields":{},"role":"tree","source_name":"tree.json"}],"mismatch":null,"ocr":null,"waiver":null},"key":"vn:vbpl:1","locators":{"n1":"loc"},"provisions":[` + node + `],"recipe_sha256":"` + hash + `","text_complete":true,"text_source":"source_tree","version":1}`
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"valid", base, true},
		{"maximum top-level ordinal", strings.Replace(base, `"ordinal":1`, `"ordinal":2147483647`, 1), true},
		{"unknown provision field", strings.Replace(base, `"ordinal":1`, `"other":1,"ordinal":1`, 1), false},
		{"null provision field", strings.Replace(base, `"label":"Điều 1"`, `"label":null`, 1), false},
		{"duplicate node", strings.Replace(base, `[`+node+`]`, `[`+node+`,`+node+`]`, 1), false},
		{"nested zero ordinal", strings.Replace(base, `[`+node+`]`, `[`+node+`,{"heading":"","kind":"other","label":"child","node_id":"n2","ordinal":0,"parent_node_id":"n1","path":"child","text":"child"}]`, 1), false},
		{"nested oversized ordinal", strings.Replace(base, `[`+node+`]`, `[`+node+`,{"heading":"","kind":"other","label":"child","node_id":"n2","ordinal":2147483648,"parent_node_id":"n1","path":"child","text":"child"}]`, 1), false},
		{"orphan locator", strings.Replace(base, `"n1":"loc"`, `"other":"loc"`, 1), false},
		{"gap missing field", strings.Replace(base, `"Cause":"",`, ``, 1), false},
		{"empty gap kind", strings.Replace(base, `"Kind":"table_text"`, `"Kind":""`, 1), false},
		{"null gap string", strings.Replace(base, `"Detail":""`, `"Detail":null`, 1), false},
		{"appendix failure in body", strings.Replace(base, `"Kind":"table_text"`, `"Kind":"appendix_unavailable"`, 1), false},
		{"tree without digest", strings.Replace(base, `"content_sha256":"`+hash+`"`, `"content_sha256":null`, 1), false},
		{"tree unknown field", strings.Replace(base, `"fields":{}`, `"fields":{"extra":0}`, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			canonical, err := releasechanges.CanonicalPayload([]byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			sum := fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))
			_, err = decodeComponentBody([]byte(canonical), "vn:vbpl:1", hash, sum)
			if (err == nil) != tc.valid {
				t.Fatalf("valid = %v, error = %v", tc.valid, err)
			}
		})
	}
}

func TestCanonicalPayload_EmptyArrayAndNull(t *testing.T) {
	got, err := releasechanges.CanonicalPayload([]byte(`{"empty":[],"null":null}`))
	if err != nil || got != `{"empty":[],"null":null}` {
		t.Fatalf("canonical payload = %q, %v", got, err)
	}
}
