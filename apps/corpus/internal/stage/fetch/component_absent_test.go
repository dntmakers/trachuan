package fetch

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/releasechanges"
)

func TestComponentAdmission_VerifiedAbsent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*componentAdmissionRequest, map[string]string)
		valid  bool
	}{
		{"diagnostic", func(*componentAdmissionRequest, map[string]string) {}, true},
		{"forged beside present", func(r *componentAdmissionRequest, _ map[string]string) { r.document = &Document{Key: r.key} }, false},
		{"unproven absence", func(r *componentAdmissionRequest, _ map[string]string) { r.absence = nil }, false},
		{"wrong absent key", func(r *componentAdmissionRequest, _ map[string]string) { r.absence.Key = "vn:vbpl:2" }, false},
		{"wrong absent digest", func(r *componentAdmissionRequest, _ map[string]string) { r.inputHash = strings.Repeat("f", 64) }, false},
		{"omitted report", func(_ *componentAdmissionRequest, m map[string]string) { m["report.json"] = `[]` }, false},
		{"extra report", func(_ *componentAdmissionRequest, m map[string]string) {
			m["report.json"] = strings.Replace(m["report.json"], `}]`, `},{"Kind":"appendix_registration_stale","Detail":"appendix:a:extra","Source":"","Origin":"","Cause":"","Endpoint":"","HTTPStatus":null,"EvidenceRef":""}]`, 1)
		}, false},
		{"wrong gap kind", func(_ *componentAdmissionRequest, m map[string]string) {
			m["report.json"] = strings.Replace(m["report.json"], "appendix_registration_stale", "appendix_unavailable", 1)
		}, false},
		{"unregistered metadata", func(_ *componentAdmissionRequest, m map[string]string) {
			m["text.json"] = strings.Replace(m["text.json"], `"id":"a"`, `"id":"other"`, 1)
		}, false},
		{"nonempty provision", func(_ *componentAdmissionRequest, m map[string]string) { m["provisions.json"] = `[{}]` }, false},
		{"present fetch digest", func(r *componentAdmissionRequest, _ map[string]string) { r.fetchHash = strings.Repeat("f", 64) }, false},
		{"served appendix", func(_ *componentAdmissionRequest, m map[string]string) {
			m["text.json"] = strings.Replace(m["text.json"], `"state":"stale"`, `"state":"served"`, 1)
		}, false},
		{"wrong registered digest", func(_ *componentAdmissionRequest, m map[string]string) {
			m["text.json"] = strings.Replace(m["text.json"], `"file_sha256":"`+strings.Repeat("a", 64)+`"`, `"file_sha256":"`+strings.Repeat("b", 64)+`"`, 1)
		}, false},
		{"missing attribution", func(_ *componentAdmissionRequest, m map[string]string) {
			m["report.json"] = strings.Replace(m["report.json"], `appendix:a:missing:source`, `appendix:a`, 1)
		}, false},
		{"unknown report field", func(_ *componentAdmissionRequest, m map[string]string) {
			m["report.json"] = strings.Replace(m["report.json"], `"Kind":`, `"Other":0,"Kind":`, 1)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, m := absentComponentFixture(t)
			tc.mutate(&r, m)
			r.dir, r.manifestHash = componentMemberFixture(t, m)
			got, err := admitComponent(r)
			if (err == nil) != tc.valid || (err != nil && got != nil) {
				t.Fatalf("valid=%v result=%v err=%v", tc.valid, got, err)
			}
			if tc.valid && (!got.diagnostic || got.body != nil) {
				t.Fatal("absence returned usable body")
			}
		})
	}
}

func TestComponentAdmission_AbsentRevisionTwo(t *testing.T) {
	for _, tc := range []struct {
		name     string
		contract string
		selected string
		valid    bool
	}{
		{"revision two", "docx-appendices/2", `,"selected_text_source":"none"`, true},
		{"revision two missing selection", "docx-appendices/2", "", false},
		{"revision two wrong selection", "docx-appendices/2", `,"selected_text_source":"ocr"`, false},
		{"revision one forbids selection", "docx-appendices/1", `,"selected_text_source":"none"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, members := absentComponentFixture(t)
			r.snapshot = strings.Replace(r.snapshot, "docx-appendices/1", tc.contract, 1)
			members["text.json"] = strings.TrimSuffix(members["text.json"], "}") + tc.selected + "}"
			r.dir, r.manifestHash = componentMemberFixture(t, members)
			got, err := admitComponent(r)
			if (err == nil) != tc.valid || (err != nil && got != nil) {
				t.Fatalf("valid=%v result=%v err=%v", tc.valid, got, err)
			}
		})
	}
}

func TestComponentAdmission_AbsentMultipleRegistrations(t *testing.T) {
	r, members := absentComponentFixture(t)
	var snapshot map[string]any
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	decl := snapshot["docx_appendices"].(map[string]any)
	registry := decl["registry_yaml"].(string)
	second := strings.Replace(registry, "  id: a\n", "  id: b\n", 1)
	second = strings.Replace(second, "  file_sha256: '"+strings.Repeat("a", 64)+"'", "  file_sha256: '"+strings.Repeat("b", 64)+"'", 1)
	registry += second
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	decl["registry_yaml"], decl["registry_sha256"] = registry, registryHash
	snapshotData, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	r.snapshot = string(snapshotData)
	r.inputHash = stage.RecipeHash("extract-components-absent-input", "1", r.key, registryHash)
	var text map[string]any
	if err = json.Unmarshal([]byte(members["text.json"]), &text); err != nil {
		t.Fatal(err)
	}
	components := text["components"].(map[string]any)
	entries := components["appendices"].([]any)
	secondMeta := make(map[string]any)
	for key, value := range entries[0].(map[string]any) {
		secondMeta[key] = value
	}
	secondMeta["id"], secondMeta["file_sha256"] = "b", strings.Repeat("b", 64)
	components["appendices"] = append(entries, secondMeta)
	textData, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	members["text.json"] = string(textData)
	var gaps []map[string]any
	if err = json.Unmarshal([]byte(members["report.json"]), &gaps); err != nil {
		t.Fatal(err)
	}
	secondGap := make(map[string]any)
	for key, value := range gaps[0] {
		secondGap[key] = value
	}
	secondGap["Detail"] = "appendix:b:"
	gaps = append(gaps, secondGap)
	reportData, err := json.Marshal(gaps)
	if err != nil {
		t.Fatal(err)
	}
	members["report.json"] = string(reportData)
	r.dir, r.manifestHash = componentMemberFixture(t, members)
	if got, admitErr := admitComponent(r); admitErr != nil || got == nil || !got.diagnostic {
		t.Fatalf("multiple registrations: %v", admitErr)
	}
	gaps[0], gaps[1] = gaps[1], gaps[0]
	reportData, err = json.Marshal(gaps)
	if err != nil {
		t.Fatal(err)
	}
	members["report.json"] = string(reportData)
	r.dir, r.manifestHash = componentMemberFixture(t, members)
	if got, admitErr := admitComponent(r); admitErr == nil || got != nil {
		t.Fatal("accepted report in wrong registration order")
	}
}

func absentComponentFixture(t *testing.T) (componentAdmissionRequest, map[string]string) {
	t.Helper()
	hash := strings.Repeat("a", 64)
	registry := "- key: 'vn:vbpl:1'\n  number: '1'\n  id: a\n  file_sha256: '" + hash + "'\n  title: Appendix\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + hash + "'\n  body_extract_sha256: '" + hash + "'\n"
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	decl := map[string]any{"registry_yaml": registry, "registry_sha256": registryHash, "body_recipe_sha256": hash, "parser_recipe_sha256": hash}
	snapshot, err := json.Marshal(map[string]any{"Recipes": map[string]string{"extract": hash}, "extract_record_contract": "docx-appendices/1", "docx_appendices": decl})
	if err != nil {
		t.Fatal(err)
	}
	detector := map[string]any{"version": 1, "ocr_check": map[string]any{"state": "not_selected"}, "tree_transcription": map[string]any{"state": "no_pair"}}
	body := map[string]any{"version": 1, "key": "vn:vbpl:1", "recipe_sha256": hash, "inputs": map[string]any{"members": []any{}, "candidates": []any{}, "ocr": nil, "waiver": nil, "mismatch": nil}, "text_source": "none", "text_complete": false, "provisions": []any{}, "locators": map[string]any{}, "gaps": []any{}, "detector_inputs": detector}
	bodyRaw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := releasechanges.CanonicalPayload(bodyRaw)
	if err != nil {
		t.Fatal(err)
	}
	bodyHash := fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))
	text := map[string]any{"text_source": "none", "text_complete": false, "detector_inputs": detector, "components": map[string]any{"body": map[string]any{"text_source": "none", "text_complete": false, "recipe_sha256": hash, "extract_sha256": bodyHash, "gap_kinds": []any{}}, "appendices": []any{map[string]any{"id": "a", "file_sha256": hash, "parser_recipe_sha256": hash, "state": "stale", "text_complete": false, "unit_count": 0}}, "provisions": map[string]any{}}}
	textRaw, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	report := `[{"Kind":"appendix_registration_stale","Detail":"appendix:a:missing:source","Source":"","Origin":"","Cause":"","Endpoint":"","HTTPStatus":null,"EvidenceRef":""}]`
	return componentAdmissionRequest{key: "vn:vbpl:1", snapshot: string(snapshot), itemRecipe: hash, inputHash: stage.RecipeHash("extract-components-absent-input", "1", "vn:vbpl:1", registryHash), absence: &verifiedFetchAbsence{Key: "vn:vbpl:1"}}, map[string]string{"text.json": string(textRaw), "body.json": canonical, "provisions.json": "[]", "report.json": report}
}
