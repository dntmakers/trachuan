package fetch

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestAdmitBodyOnly_RejectsInconsistentVerifiedMembers(t *testing.T) {
	hash := strings.Repeat("a", 64)
	node := `{"heading":"","kind":"dieu","label":"Article","node_id":"n1","ordinal":1,"parent_node_id":null,"path":"dieu-1","text":"body"}`
	detector := `{"ocr_check":{"state":"not_selected"},"tree_transcription":{"state":"no_pair"},"version":1}`
	body := `{"detector_inputs":` + detector + `,"gaps":[],"inputs":{"candidates":[],"members":[],"mismatch":null,"ocr":null,"waiver":null},"key":"vn:vbpl:1","locators":{"n1":"loc"},"provisions":[` + node + `],"recipe_sha256":"` + hash + `","text_complete":true,"text_source":"source_tree","version":1}`
	bodyHash := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	text := `{"text_source":"source_tree","text_complete":true,"detector_inputs":` + detector + `,"components":{"body":{"text_source":"source_tree","text_complete":true,"recipe_sha256":"` + hash + `","extract_sha256":"` + bodyHash + `","gap_kinds":[]},"appendices":[],"provisions":{"n1":{"component":"body","text_source":"source_tree","locator":"loc"}}}}`
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte("[]")))
	decl := `{"registry_yaml":"[]","registry_sha256":"` + registryHash + `","body_recipe_sha256":"` + hash + `","parser_recipe_sha256":"` + hash + `"}`
	snapshot := `{"Recipes":{"extract":"` + hash + `"},"extract_record_contract":"docx-appendices/1","docx_appendices":` + decl + `}`
	for _, tc := range []struct {
		name   string
		mutate func(map[string]string, *componentAdmissionRequest)
		valid  bool
	}{
		{"valid", func(map[string]string, *componentAdmissionRequest) {}, true},
		{"body node differs", func(m map[string]string, _ *componentAdmissionRequest) {
			m["provisions.json"] = strings.Replace(m["provisions.json"], `"text":"body"`, `"text":"forged"`, 1)
		}, false},
		{"missing node metadata", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], `"n1":{"component":"body","text_source":"source_tree","locator":"loc"}`, ``, 1)
		}, false},
		{"wrong locator", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], `"locator":"loc"`, `"locator":"wrong"`, 1)
		}, false},
		{"report changed", func(m map[string]string, _ *componentAdmissionRequest) { m["report.json"] = `[{"Kind":"x"}]` }, false},
		{"registry digest mismatch", func(_ map[string]string, r *componentAdmissionRequest) {
			r.snapshot = strings.Replace(r.snapshot, registryHash, hash, 1)
		}, false},
		{"extract recipe mismatch", func(_ map[string]string, r *componentAdmissionRequest) { r.itemRecipe = strings.Repeat("b", 64) }, false},
		{"planned digest mismatch", func(_ map[string]string, r *componentAdmissionRequest) { r.inputHash = hash }, false},
		{"wrong fetch key", func(_ map[string]string, r *componentAdmissionRequest) { r.document = &Document{Key: "vn:vbpl:2"} }, false},
		{"body digest mismatch", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], bodyHash, hash, 1)
		}, false},
		{"gap kinds mismatch", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], `"gap_kinds":[]`, `"gap_kinds":["table_text"]`, 1)
		}, false},
		{"null gap kind", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], `"gap_kinds":[]`, `"gap_kinds":[null]`, 1)
		}, false},
		{"empty gap kind", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], `"gap_kinds":[]`, `"gap_kinds":[""]`, 1)
		}, false},
		{"duplicate gap kinds", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], `"gap_kinds":[]`, `"gap_kinds":["x","x"]`, 1)
		}, false},
		{"extra node", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], `"n1":{"component"`, `"extra":{"component":"body","text_source":"source_tree","locator":null},"n1":{"component"`, 1)
		}, false},
		{"forbidden cells", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], `"locator":"loc"`, `"locator":"loc","cells":["body"]`, 1)
		}, false},
		{"unknown text field", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], `"text_source":"source_tree"`, `"unexpected":true,"text_source":"source_tree"`, 1)
		}, false},
		{"duplicate nested field", func(m map[string]string, _ *componentAdmissionRequest) {
			m["text.json"] = strings.Replace(m["text.json"], `"locator":"loc"`, `"locator":"loc","locator":"loc"`, 1)
		}, false},
		{"invalid parser digest", func(_ map[string]string, r *componentAdmissionRequest) {
			r.snapshot = strings.Replace(r.snapshot, `"parser_recipe_sha256":"`+hash+`"`, `"parser_recipe_sha256":null`, 1)
		}, false},
		{"absent unsupported", func(_ map[string]string, r *componentAdmissionRequest) { r.document = nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			members := map[string]string{"text.json": text, "body.json": body, "provisions.json": `[` + node + `]`, "report.json": `[]`}
			verified, err := DecodeDetectorInputsV1([]byte(detector), "source_tree")
			if err != nil {
				t.Fatal(err)
			}
			request := componentAdmissionRequest{key: "vn:vbpl:1", snapshot: snapshot, itemRecipe: hash, document: &Document{Key: "vn:vbpl:1"}, fetchHash: hash, inputHash: stage.RecipeHash("extract-components-input", "1", hash, registryHash), selection: &verifiedComponentSelection{Source: "source_tree", Detector: verified, InputHash: hash, BodyInputsSHA256: componentTestBodyInputsHash(t, body)}}
			tc.mutate(members, &request)
			request.dir, request.manifestHash = componentMemberFixture(t, members)
			got, err := admitComponent(request)
			if (err == nil) != tc.valid || (err != nil && got != nil) {
				t.Fatalf("valid=%v, result=%v, error=%v", tc.valid, got, err)
			}
		})
	}
}
