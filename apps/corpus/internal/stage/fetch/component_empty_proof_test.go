package fetch

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/releasechanges"
)

func TestComponentAdmission_SelectedEmptyRequiresProof(t *testing.T) {
	for _, source := range []string{"html_transcription", "ocr"} {
		t.Run(source, func(t *testing.T) {
			state, verdict := "not_selected", ""
			if source == "ocr" {
				state, verdict = "checked", "clean"
			}
			r := componentLineageFixture(t, source, state, verdict, "")
			r.snapshot = strings.Replace(r.snapshot, "docx-appendices/1", "docx-appendices/2", 1)
			members := make(map[string]string)
			for _, name := range []string{"text.json", "body.json", "provisions.json", "report.json"} {
				data, err := os.ReadFile(filepath.Join(r.dir, name))
				if err != nil {
					t.Fatal(err)
				}
				members[name] = string(data)
			}
			var body, text map[string]any
			if err := json.Unmarshal([]byte(members["body.json"]), &body); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(members["text.json"]), &text); err != nil {
				t.Fatal(err)
			}
			body["text_source"], body["text_complete"], body["provisions"], body["locators"] = "none", false, []any{}, map[string]any{}
			gaps := []any{map[string]any{"Kind": "no_tree", "Detail": "", "Source": "", "Origin": "", "Cause": "", "Endpoint": "", "HTTPStatus": nil, "EvidenceRef": ""}}
			body["gaps"] = gaps
			gapsJSON, err := json.Marshal(gaps)
			if err != nil {
				t.Fatal(err)
			}
			bodyRaw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			canonical, err := releasechanges.CanonicalPayload(bodyRaw)
			if err != nil {
				t.Fatal(err)
			}
			bodyHash := fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))
			text["selected_text_source"], text["text_source"], text["text_complete"] = source, "none", false
			components := text["components"].(map[string]any)
			meta := components["body"].(map[string]any)
			meta["text_source"], meta["text_complete"], meta["extract_sha256"], meta["gap_kinds"] = "none", false, bodyHash, []any{"no_tree"}
			components["provisions"] = map[string]any{}
			textRaw, err := json.Marshal(text)
			if err != nil {
				t.Fatal(err)
			}
			members["text.json"], members["body.json"], members["provisions.json"], members["report.json"] = string(textRaw), canonical, "[]", string(gapsJSON)
			r.dir, r.manifestHash = componentMemberFixture(t, members)
			if _, err = admitComponent(r); err == nil {
				t.Fatal("accepted empty result without proof")
			}
			e := committedComponentEvidence{dir: r.dir, manifestHash: r.manifestHash, key: r.key, snapshot: r.snapshot, itemRecipe: r.itemRecipe, fetchHash: r.fetchHash, inputHash: r.inputHash, document: r.document}
			if _, err = admitCommittedComponent(e); err != nil {
				t.Fatalf("committed empty result: %v", err)
			}
			for _, name := range []string{"selected_text_source", "text_source", "text_complete", "detector_inputs", "components"} {
				delete(text, name)
			}
			payload, err := json.Marshal(text)
			if err != nil {
				t.Fatal(err)
			}
			r.emptyProof = &ComponentEmptyProof{GapsJSON: gapsJSON, PayloadJSON: payload}
			if _, err = admitComponent(r); err != nil {
				t.Fatalf("matching proof rejected: %v", err)
			}
			r.emptyProof.GapsJSON = []byte(`[{"Kind":"no_tree"}]`)
			if _, err = admitComponent(r); err == nil {
				t.Fatal("accepted changed proof")
			}
		})
	}
}

func TestComponentEmptyProof_BindsPayloadAndGaps(t *testing.T) {
	fields := map[string]json.RawMessage{"text_source": []byte(`"none"`), "selected_text_source": []byte(`"html_transcription"`), "text_complete": []byte(`false`), "detector_inputs": []byte(`{}`), "components": []byte(`{}`), "file_name": []byte(`"text.html"`), "paragraphs": []byte(`null`)}
	gaps := json.RawMessage(`[{"Kind":"no_tree"}]`)
	for _, tc := range []struct {
		name  string
		proof *ComponentEmptyProof
		valid bool
	}{
		{"matching", &ComponentEmptyProof{GapsJSON: gaps, PayloadJSON: []byte(`{"paragraphs":null,"file_name":"text.html"}`)}, true},
		{"missing proof", nil, false},
		{"changed gap", &ComponentEmptyProof{GapsJSON: []byte(`[]`), PayloadJSON: []byte(`{"file_name":"text.html","paragraphs":null}`)}, false},
		{"changed payload", &ComponentEmptyProof{GapsJSON: gaps, PayloadJSON: []byte(`{"file_name":"other","paragraphs":null}`)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := verifyComponentEmptyProof(fields, gaps, tc.proof); (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
		})
	}
}
