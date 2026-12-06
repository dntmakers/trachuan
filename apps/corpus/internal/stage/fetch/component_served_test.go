package fetch

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestComponentAdmission_ServedAppendix(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*componentAdmissionRequest, map[string]string)
		valid  bool
	}{
		{"served", func(*componentAdmissionRequest, map[string]string) {}, true},
		{"table gap on complete appendix", func(_ *componentAdmissionRequest, m map[string]string) {
			m["report.json"] = `[{"Kind":"table_text","Detail":"appendix:sample:","Source":"","Origin":"","Cause":"","Endpoint":"","HTTPStatus":null,"EvidenceRef":""}]`
		}, false},
		{"missing parser proof", func(r *componentAdmissionRequest, _ map[string]string) { r.appendixEvidence = nil }, false},
		{"swapped proof", func(r *componentAdmissionRequest, _ map[string]string) { r.appendixEvidence[0].ID = "other" }, false},
		{"altered parser text", func(r *componentAdmissionRequest, _ map[string]string) {
			r.appendixEvidence[0].Units[1].Provision.Text = "forged"
		}, false},
		{"missing cell evidence", func(r *componentAdmissionRequest, _ map[string]string) { r.appendixEvidence[0].Units[2].Cells = nil }, false},
		{"wrong cells", func(_ *componentAdmissionRequest, m map[string]string) {
			m["text.json"] = strings.Replace(m["text.json"], `"ô một"`, `"changed"`, 1)
		}, false},
		{"wrong locator", func(_ *componentAdmissionRequest, m map[string]string) {
			m["text.json"] = strings.Replace(m["text.json"], ":table:1:row:1", ":table:1:row:2", 1)
		}, false},
		{"missing appendix node", func(r *componentAdmissionRequest, _ map[string]string) {
			r.appendixEvidence[0].Units = r.appendixEvidence[0].Units[:2]
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, members := servedComponentFixture(t)
			tc.mutate(&r, members)
			r.dir, r.manifestHash = componentMemberFixture(t, members)
			got, err := admitComponent(r)
			if (err == nil) != tc.valid || (err != nil && got != nil) {
				t.Fatalf("valid=%v got=%v err=%v", tc.valid, got, err)
			}
		})
	}
}

func TestComponentAdmission_RegistrationGroupsCannotInterleave(t *testing.T) {
	r, members := servedComponentFixture(t)
	var snapshot map[string]any
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	decl := snapshot["docx_appendices"].(map[string]any)
	registry := decl["registry_yaml"].(string)
	otherHash := strings.Repeat("b", 64)
	second := strings.Replace(registry, "  id: sample\n", "  id: zeta\n", 1)
	second = strings.Replace(second, "  file_sha256: '"+strings.Repeat("a", 64)+"'", "  file_sha256: '"+otherHash+"'", 1)
	registry += second
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	decl["registry_yaml"], decl["registry_sha256"] = registry, registryHash
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	r.snapshot = string(data)
	r.inputHash = stage.RecipeHash("extract-components-input", "1", r.selection.InputHash, registryHash)
	r.document.Files = append(r.document.Files, DocumentFile{Name: "zeta.docx", SHA256: otherHash})
	proof := r.appendixEvidence[0]
	proof.ID, proof.FileSHA256 = "zeta", otherHash
	proof.Units = append([]verifiedAppendixUnit(nil), proof.Units...)
	var rootID string
	for i := range proof.Units {
		unit := &proof.Units[i]
		unit.Provision.Path = strings.Replace(unit.Provision.Path, "appendix-sample", "appendix-zeta", 1)
		unit.Locator = strings.Replace(unit.Locator, strings.Repeat("a", 64), otherHash, 1)
		if i == 0 {
			unit.Provision.Label = "Phụ lục zeta"
			unit.Provision.Ordinal = 2
		} else {
			unit.Provision.ParentNodeID = &rootID
		}
		_, unit.Provision.NodeID, err = appendixIdentity(unit.Provision.Path, otherHash, unit.Provision.Text)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			rootID = unit.Provision.NodeID
		}
	}
	r.appendixEvidence = append(r.appendixEvidence, proof)
	var text map[string]any
	if err = json.Unmarshal([]byte(members["text.json"]), &text); err != nil {
		t.Fatal(err)
	}
	components := text["components"].(map[string]any)
	metas := components["appendices"].([]any)
	components["appendices"] = append(metas, map[string]any{"id": "zeta", "file_sha256": otherHash, "parser_recipe_sha256": proof.ParserRecipe, "state": "served", "text_complete": true, "unit_count": len(proof.Units)})
	nodes := components["provisions"].(map[string]any)
	var rows []componentBodyProvision
	if err = json.Unmarshal([]byte(members["provisions.json"]), &rows); err != nil {
		t.Fatal(err)
	}
	for _, unit := range proof.Units {
		rows = append(rows, unit.Provision)
		meta := map[string]any{"component": "zeta", "text_source": "docx", "locator": unit.Locator}
		if unit.Cells != nil {
			meta["cells"] = unit.Cells
		}
		nodes[unit.Provision.NodeID] = meta
	}
	data, err = json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	members["text.json"] = string(data)
	data, err = json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	members["provisions.json"] = string(data)
	r.dir, r.manifestHash = componentMemberFixture(t, members)
	if got, admitErr := admitComponent(r); admitErr != nil || got == nil {
		t.Fatalf("ordered groups: %v", admitErr)
	}
	rows[2], rows[4] = rows[4], rows[2]
	data, err = json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	members["provisions.json"] = string(data)
	r.dir, r.manifestHash = componentMemberFixture(t, members)
	if got, admitErr := admitComponent(r); admitErr == nil || got != nil {
		t.Fatal("accepted interleaved groups")
	}
}

func servedComponentFixture(t *testing.T) (componentAdmissionRequest, map[string]string) {
	t.Helper()
	r, members := presentFailedFixture(t, "unreadable")
	hash := strings.Repeat("a", 64)
	var snapshot map[string]any
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	decl := snapshot["docx_appendices"].(map[string]any)
	registry := decl["registry_yaml"].(string)
	registry = strings.Replace(registry, "  id: a\n", "  id: sample\n", 1)
	registry = strings.Replace(registry, "  title: Appendix\n", "  title: 'Phụ lục \"mẫu\"'\n", 1)
	registry = strings.Replace(registry, strings.Repeat("b", 64), hash, 1)
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	decl["registry_yaml"], decl["registry_sha256"] = registry, registryHash
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	r.snapshot = string(encoded)
	r.inputHash = stage.RecipeHash("extract-components-input", "1", r.selection.InputHash, registryHash)
	r.document.Files = []DocumentFile{{Name: "sample.docx", SHA256: hash}}
	rootID := "tx:bb1c58cd9300092bbdf71ba8d1926d9bf9057a4a16af2be1f67b649802f39fb8"
	paragraphID := "tx:3c25006ae60c10bf5e6cd123a697226c07b1ffb1ddb5edb766d5ed06bce9d3df"
	rowID := "tx:55b0ea923d7c45511381ef05947bb119b0a3b6f30335275a7cc834d6bc175a93"
	root := componentBodyProvision{NodeID: rootID, Kind: "other", Label: "Phụ lục sample", Heading: `Phụ lục "mẫu"`, Ordinal: 1, Path: "appendix-sample", Text: `Phụ lục "mẫu"`}
	paragraph := componentBodyProvision{NodeID: paragraphID, ParentNodeID: &rootID, Kind: "other", Label: "Đoạn 1", Ordinal: 1, Path: "appendix-sample/doan-1", Text: `Đoạn \\ văn`}
	row := componentBodyProvision{NodeID: rowID, ParentNodeID: &rootID, Kind: "other", Label: "Bảng 1, hàng 1", Ordinal: 2, Path: "appendix-sample/bang-1/hang-1", Text: "ô một | ô hai\ncuối"}
	units := []verifiedAppendixUnit{{Provision: root, Locator: "file:" + hash}, {Provision: paragraph, Locator: "file:" + hash + ":block:1"}, {Provision: row, Locator: "file:" + hash + ":table:1:row:1", Cells: []string{"ô một", "ô hai\ncuối"}}}
	r.appendixEvidence = []verifiedAppendixEvidence{{Key: r.key, ID: "sample", FileSHA256: hash, ParserRecipe: hash, State: "served", Complete: true, Units: units}}
	var provisions []any
	if err = json.Unmarshal([]byte(members["provisions.json"]), &provisions); err != nil {
		t.Fatal(err)
	}
	for _, unit := range units {
		provisions = append(provisions, unit.Provision)
	}
	encoded, err = json.Marshal(provisions)
	if err != nil {
		t.Fatal(err)
	}
	members["provisions.json"] = string(encoded)
	var text map[string]any
	if err = json.Unmarshal([]byte(members["text.json"]), &text); err != nil {
		t.Fatal(err)
	}
	text["text_source"], text["text_complete"] = "mixed", true
	components := text["components"].(map[string]any)
	components["appendices"] = []any{map[string]any{"id": "sample", "file_sha256": hash, "parser_recipe_sha256": hash, "state": "served", "text_complete": true, "unit_count": 3}}
	nodes := components["provisions"].(map[string]any)
	for _, unit := range units {
		meta := map[string]any{"component": "sample", "text_source": "docx", "locator": unit.Locator}
		if unit.Cells != nil {
			meta["cells"] = unit.Cells
		}
		nodes[unit.Provision.NodeID] = meta
	}
	encoded, err = json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	members["text.json"] = string(encoded)
	members["report.json"] = `[]`
	return r, members
}
