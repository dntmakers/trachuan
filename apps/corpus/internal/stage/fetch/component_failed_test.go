package fetch

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestComponentAdmission_PresentFailedAppendix(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		mutate      func(*componentAdmissionRequest, map[string]string)
		valid       bool
	}{
		{"stale", "stale", func(*componentAdmissionRequest, map[string]string) {}, true},
		{"unavailable", "unavailable", func(*componentAdmissionRequest, map[string]string) {}, true},
		{"unreadable", "unreadable", func(*componentAdmissionRequest, map[string]string) {}, true},
		{"missing independent proof", "unreadable", func(r *componentAdmissionRequest, _ map[string]string) { r.appendixEvidence = nil }, false},
		{"proof wrong document", "unreadable", func(r *componentAdmissionRequest, _ map[string]string) { r.appendixEvidence[0].Key = "vn:vbpl:2" }, false},
		{"proof wrong registration", "unreadable", func(r *componentAdmissionRequest, _ map[string]string) { r.appendixEvidence[0].ID = "other" }, false},
		{"proof wrong parser", "unreadable", func(r *componentAdmissionRequest, _ map[string]string) {
			r.appendixEvidence[0].ParserRecipe = strings.Repeat("b", 64)
		}, false},
		{"stale precedence", "unreadable", func(r *componentAdmissionRequest, _ map[string]string) { r.document.Number = "different" }, false},
		{"missing failure report", "unavailable", func(_ *componentAdmissionRequest, m map[string]string) { m["report.json"] = `[]` }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, members := presentFailedFixture(t, tc.state)
			tc.mutate(&r, members)
			r.dir, r.manifestHash = componentMemberFixture(t, members)
			got, err := admitComponent(r)
			if (err == nil) != tc.valid || (err != nil && got != nil) {
				t.Fatalf("valid=%v result=%v error=%v", tc.valid, got, err)
			}
		})
	}
}

func TestComponentAdmission_SwappedAppendixEvidence(t *testing.T) {
	r, members := presentFailedFixture(t, "unreadable")
	var snapshot map[string]any
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	decl := snapshot["docx_appendices"].(map[string]any)
	registry := decl["registry_yaml"].(string)
	second := strings.Replace(registry, "  id: a\n", "  id: b\n", 1)
	second = strings.Replace(second, strings.Repeat("b", 64), strings.Repeat("c", 64), 1)
	registry += second
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	decl["registry_yaml"], decl["registry_sha256"] = registry, registryHash
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	r.snapshot = string(data)
	r.inputHash = stage.RecipeHash("extract-components-input", "1", r.selection.InputHash, registryHash)
	r.document.Files = append(r.document.Files, DocumentFile{Name: "other.docx", SHA256: strings.Repeat("c", 64)})
	proof := r.appendixEvidence[0]
	proof.ID, proof.FileSHA256 = "b", strings.Repeat("c", 64)
	r.appendixEvidence = append(r.appendixEvidence, proof)
	var text map[string]any
	if err = json.Unmarshal([]byte(members["text.json"]), &text); err != nil {
		t.Fatal(err)
	}
	components := text["components"].(map[string]any)
	metas := components["appendices"].([]any)
	secondMeta := make(map[string]any)
	for key, value := range metas[0].(map[string]any) {
		secondMeta[key] = value
	}
	secondMeta["id"], secondMeta["file_sha256"] = "b", strings.Repeat("c", 64)
	components["appendices"] = append(metas, secondMeta)
	data, err = json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	members["text.json"] = string(data)
	var gaps []map[string]any
	if err = json.Unmarshal([]byte(members["report.json"]), &gaps); err != nil {
		t.Fatal(err)
	}
	secondGap := make(map[string]any)
	for key, value := range gaps[0] {
		secondGap[key] = value
	}
	secondGap["Detail"] = "appendix:b:reason"
	gaps = append(gaps, secondGap)
	data, err = json.Marshal(gaps)
	if err != nil {
		t.Fatal(err)
	}
	members["report.json"] = string(data)
	r.dir, r.manifestHash = componentMemberFixture(t, members)
	if got, admitErr := admitComponent(r); admitErr != nil || got == nil {
		t.Fatalf("valid evidence: %v", admitErr)
	}
	r.appendixEvidence[0].FileSHA256, r.appendixEvidence[1].FileSHA256 = r.appendixEvidence[1].FileSHA256, r.appendixEvidence[0].FileSHA256
	if got, admitErr := admitComponent(r); admitErr == nil || got != nil {
		t.Fatal("accepted evidence swapped between registrations")
	}
}

func presentFailedFixture(t *testing.T, state string) (componentAdmissionRequest, map[string]string) {
	t.Helper()
	r := componentLineageFixture(t, "source_tree", "not_selected", "", "")
	members := map[string]string{}
	for _, name := range []string{"text.json", "body.json", "provisions.json", "report.json"} {
		data, err := os.ReadFile(filepath.Join(r.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		members[name] = string(data)
	}
	hash, fileHash := strings.Repeat("a", 64), strings.Repeat("b", 64)
	bodyHash := fmt.Sprintf("%x", sha256.Sum256([]byte(members["body.json"])))
	if state == "stale" {
		bodyHash = strings.Repeat("c", 64)
	}
	registry := "- key: 'vn:vbpl:1'\n  number: '1'\n  id: a\n  file_sha256: '" + fileHash + "'\n  title: Appendix\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + hash + "'\n  body_extract_sha256: '" + bodyHash + "'\n"
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	var snapshot map[string]any
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	decl := snapshot["docx_appendices"].(map[string]any)
	decl["registry_yaml"], decl["registry_sha256"] = registry, registryHash
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	r.snapshot = string(raw)
	r.inputHash = stage.RecipeHash("extract-components-input", "1", r.selection.InputHash, registryHash)
	r.document.Number = "1"
	if state == "unreadable" {
		r.document.Files = []DocumentFile{{Name: "appendix.docx", SHA256: fileHash}}
	}
	if state != "stale" {
		r.appendixEvidence = []verifiedAppendixEvidence{{Key: r.key, ID: "a", FileSHA256: fileHash, ParserRecipe: hash, State: state}}
	}
	var text map[string]any
	if err = json.Unmarshal([]byte(members["text.json"]), &text); err != nil {
		t.Fatal(err)
	}
	text["text_complete"] = false
	text["components"].(map[string]any)["appendices"] = []any{map[string]any{"id": "a", "file_sha256": fileHash, "parser_recipe_sha256": hash, "state": state, "text_complete": false, "unit_count": 0}}
	raw, err = json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	members["text.json"] = string(raw)
	kind := map[string]string{"stale": "appendix_registration_stale", "unavailable": "appendix_unavailable", "unreadable": "appendix_unreadable"}[state]
	members["report.json"] = `[{"Kind":"` + kind + `","Detail":"appendix:a:reason","Source":"","Origin":"","Cause":"","Endpoint":"","HTTPStatus":null,"EvidenceRef":""}]`
	return r, members
}
