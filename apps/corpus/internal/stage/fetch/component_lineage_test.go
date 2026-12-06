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
	"danny.vn/trachuan/internal/releasechanges"
)

func TestComponentAdmission_VerifiedSelection(t *testing.T) {
	for _, tc := range []struct{ name, source, state, verdict, gap string }{
		{"tree", "source_tree", "not_selected", "", ""},
		{"tree checked", "source_tree", "checked", "rejected", ""},
		{"transcription", "html_transcription", "not_selected", "", ""},
		{"ocr served", "ocr", "checked", "clean", ""},
		{"ocr withheld", "none", "checked", "rejected", "ocr_rejected"},
		{"ocr unavailable", "none", "unavailable", "", "needs_ocr"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := componentLineageFixture(t, tc.source, tc.state, tc.verdict, tc.gap)
			got, err := admitComponent(request)
			if err != nil || got == nil {
				t.Fatalf("valid selection rejected: %v", err)
			}
			changed := *request.selection
			changed.Detector.OCRCheck.State = "unavailable"
			if tc.state == "unavailable" {
				changed.Detector.OCRCheck.State = "not_selected"
			}
			request.selection = &changed
			got, err = admitComponent(request)
			if err == nil || got != nil {
				t.Fatalf("changed trusted observation accepted: %v", err)
			}
			if tc.state == "checked" {
				request = componentLineageFixture(t, tc.source, tc.state, tc.verdict, tc.gap)
				request.document.Files = nil
				got, err = admitComponent(request)
				if err == nil || got != nil {
					t.Fatal("accepted missing checked PDF")
				}
			}
		})
	}
}

func TestComponentAdmission_RevisionTwoPresent(t *testing.T) {
	for _, source := range []string{"source_tree", "html_transcription", "ocr", "none"} {
		t.Run(source, func(t *testing.T) {
			state, verdict, gap := "not_selected", "", ""
			switch source {
			case "ocr":
				state, verdict = "checked", "clean"
			case "none":
				state, gap = "unavailable", "needs_ocr"
			}
			r := componentLineageFixture(t, source, state, verdict, gap)
			r.snapshot = strings.Replace(r.snapshot, "docx-appendices/1", "docx-appendices/2", 1)
			members := make(map[string]string)
			for _, name := range []string{"text.json", "body.json", "provisions.json", "report.json"} {
				data, err := os.ReadFile(filepath.Join(r.dir, name))
				if err != nil {
					t.Fatal(err)
				}
				members[name] = string(data)
			}
			members["text.json"] = strings.TrimSuffix(members["text.json"], "}") + `,"selected_text_source":"` + source + `"}`
			r.dir, r.manifestHash = componentMemberFixture(t, members)
			if _, err := admitComponent(r); err != nil {
				t.Fatalf("revision two rejected: %v", err)
			}
		})
	}
}

func TestComponentAdmission_RejectsSwappedIdentities(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*componentAdmissionRequest, map[string]string)
	}{
		{"missing selection", func(r *componentAdmissionRequest, _ map[string]string) { r.selection = nil }},
		{"missing trusted inputs", func(r *componentAdmissionRequest, _ map[string]string) { r.selection.BodyInputsSHA256 = "" }},
		{"wrong trusted inputs", func(r *componentAdmissionRequest, _ map[string]string) {
			r.selection.BodyInputsSHA256 = strings.Repeat("f", 64)
		}},
		{"wrong selected source", func(r *componentAdmissionRequest, _ map[string]string) { r.selection.Source = "none" }},
		{"wrong selected filename", func(r *componentAdmissionRequest, _ map[string]string) { r.selection.FileName = "other.pdf" }},
		{"wrong selected digest", func(r *componentAdmissionRequest, _ map[string]string) {
			r.selection.FileSHA256 = strings.Repeat("f", 64)
		}},
		{"wrong fetch", func(r *componentAdmissionRequest, _ map[string]string) { r.fetchHash = strings.Repeat("f", 64) }},
		{"missing fetch file", func(r *componentAdmissionRequest, _ map[string]string) { r.document.Files = nil }},
		{"wrong selection input", func(r *componentAdmissionRequest, _ map[string]string) {
			r.selection.InputHash = strings.Repeat("f", 64)
		}},
		{"wrong trusted check", func(r *componentAdmissionRequest, _ map[string]string) {
			r.selection.Detector.OCRCheck.ResultSHA256 = strings.Repeat("e", 64)
		}},
		{"missing text claim", func(_ *componentAdmissionRequest, m map[string]string) {
			m["text.json"] = strings.Replace(m["text.json"], `"checker_id":"checker",`, "", 1)
		}},
		{"swapped text check", func(_ *componentAdmissionRequest, m map[string]string) {
			m["text.json"] = strings.Replace(m["text.json"], `"result_sha256":"`+strings.Repeat("d", 64)+`"`, `"result_sha256":"`+strings.Repeat("e", 64)+`"`, 1)
		}},
		{"null OCR identity", func(_ *componentAdmissionRequest, m map[string]string) {
			m["text.json"] = strings.Replace(m["text.json"], `"engine_id":"engine"`, `"engine_id":null`, 1)
		}},
		{"unknown payload field", func(_ *componentAdmissionRequest, m map[string]string) {
			m["text.json"] = strings.Replace(m["text.json"], `"file_name":"scan.pdf"`, `"unknown":1,"file_name":"scan.pdf"`, 1)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := componentLineageFixture(t, "ocr", "checked", "clean", "")
			members := make(map[string]string)
			for _, name := range []string{"text.json", "body.json", "provisions.json", "report.json"} {
				data, err := os.ReadFile(filepath.Join(r.dir, name))
				if err != nil {
					t.Fatal(err)
				}
				members[name] = string(data)
			}
			tc.mutate(&r, members)
			r.dir, r.manifestHash = componentMemberFixture(t, members)
			got, err := admitComponent(r)
			if err == nil || got != nil {
				t.Fatalf("accepted changed identity: %v", err)
			}
		})
	}
}

func TestComponentAdmission_RejectsMissingTranscriptionTrace(t *testing.T) {
	r := componentLineageFixture(t, "html_transcription", "not_selected", "", "")
	members := make(map[string]string)
	for _, name := range []string{"text.json", "body.json", "provisions.json", "report.json"} {
		data, err := os.ReadFile(filepath.Join(r.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		members[name] = string(data)
	}
	oldHash := fmt.Sprintf("%x", sha256.Sum256([]byte(members["body.json"])))
	var body map[string]any
	if err := json.Unmarshal([]byte(members["body.json"]), &body); err != nil {
		t.Fatal(err)
	}
	body["inputs"].(map[string]any)["members"] = []any{}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := releasechanges.CanonicalPayload(raw)
	if err != nil {
		t.Fatal(err)
	}
	newHash := fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))
	members["body.json"] = canonical
	members["text.json"] = strings.Replace(members["text.json"], oldHash, newHash, 1)
	r.dir, r.manifestHash = componentMemberFixture(t, members)
	got, err := admitComponent(r)
	if err == nil || got != nil {
		t.Fatal("accepted missing transcription trace")
	}
}

func componentLineageFixture(t *testing.T, source, state, verdict, gap string) componentAdmissionRequest {
	t.Helper()
	hash, pdf, ocrText, check := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	observation := map[string]any{"state": state}
	if state == "checked" {
		observation = map[string]any{"state": "checked", "pdf_sha256": pdf, "engine_id": "engine", "text_sha256": ocrText, "checker_id": "checker", "result_sha256": check, "same_document": verdict == "clean", "verdict": verdict, "has_missing_text": false, "page_count": 1, "paragraph_count": 0, "line_count": 1, "scope_count": 0, "other_items": 0, "items": []any{}}
	}
	detector := map[string]any{"version": 1, "ocr_check": observation, "tree_transcription": map[string]any{"state": "no_pair"}}
	detectorBytes, err := json.Marshal(detector)
	if err != nil {
		t.Fatal(err)
	}
	trusted, err := DecodeDetectorInputsV1(detectorBytes, source)
	if err != nil {
		t.Fatal(err)
	}
	node := map[string]any{"node_id": "n1", "parent_node_id": nil, "kind": "dieu", "label": "Article", "heading": "", "ordinal": 1, "path": "dieu-1", "text": "body"}
	provisions := []any{node}
	locators := map[string]any{"n1": "loc"}
	metadata := map[string]any{"n1": map[string]any{"component": "body", "text_source": source, "locator": "loc"}}
	if source == "none" {
		provisions = []any{}
		locators = map[string]any{}
		metadata = map[string]any{}
	}
	members := []any{}
	if source == "html_transcription" {
		members = append(members, map[string]any{"role": "transcription", "source_name": "text.html", "fields": map[string]any{"Name": "text.html", "SHA256": hash, "Size": 1}, "content_sha256": hash})
	}
	var ocr any
	if state == "checked" {
		members = append(members, map[string]any{"role": "pdf", "source_name": "scan.pdf", "fields": map[string]any{"Name": "scan.pdf", "SHA256": pdf}, "content_sha256": pdf})
		ocr = map[string]any{"engine": "engine", "text_sha256": ocrText, "check_sha256": check}
	}
	inputs := map[string]any{"members": members, "candidates": []any{}, "ocr": ocr, "waiver": nil, "mismatch": nil}
	complete := source != "none"
	body := map[string]any{"version": 1, "key": "vn:vbpl:1", "recipe_sha256": hash, "inputs": inputs, "text_source": source, "text_complete": complete, "provisions": provisions, "locators": locators, "gaps": []any{}, "detector_inputs": detector}
	bodyRaw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := releasechanges.CanonicalPayload(bodyRaw)
	if err != nil {
		t.Fatal(err)
	}
	bodyHash := fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))
	text := map[string]any{"text_source": source, "text_complete": complete, "detector_inputs": detector, "components": map[string]any{"body": map[string]any{"text_source": source, "text_complete": complete, "recipe_sha256": hash, "extract_sha256": bodyHash, "gap_kinds": []any{}}, "appendices": []any{}, "provisions": metadata}}
	if source != "source_tree" {
		text["file_name"] = ""
		text["sha256"] = ""
		text["paragraphs"] = nil
		text["scopes"] = nil
		text["counts"] = map[string]any{"Paragraphs": 0, "Characters": 0, "ProvisionCharacters": 0, "TableCharacters": 0, "Images": 0}
		text["provisions"] = nil
	}
	if gap != "" {
		text["gap"] = gap
	}
	fileName, fileDigest := "", ""
	if source == "html_transcription" {
		fileName, fileDigest = "text.html", hash
	}
	if source == "ocr" {
		fileName, fileDigest = "scan.pdf", pdf
	}
	if fileName != "" {
		text["file_name"], text["sha256"] = fileName, fileDigest
	}
	if source == "ocr" {
		text["engine_id"] = "engine"
		text["text_sha256"] = ocrText
		text["checker_id"] = "checker"
		text["result_sha256"] = check
		text["flagged"] = 0
	}
	textRaw, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	provRaw, err := json.Marshal(provisions)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"text.json": string(textRaw), "body.json": canonical, "provisions.json": string(provRaw), "report.json": "[]"}
	dir, manifest := componentMemberFixture(t, files)
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte("[]")))
	snapshot := `{"Recipes":{"extract":"` + hash + `"},"extract_record_contract":"docx-appendices/1","docx_appendices":{"registry_yaml":"[]","registry_sha256":"` + registryHash + `","body_recipe_sha256":"` + hash + `","parser_recipe_sha256":"` + hash + `"}}`
	bodyInput := ExtractInputHash(hash, source)
	if source == "none" {
		bodyInput = ExtractInputHash(hash, source, gap)
	}
	if source == "ocr" {
		bodyInput = ExtractInputHash(hash, source, ocrText, check)
	}
	if state == "checked" {
		bodyInput = ExtractObservationInputHash(bodyInput, pdf, "engine", ocrText, "checker", check)
	}
	fetchFiles := []DocumentFile{{Name: fileName, SHA256: fileDigest}}
	if state == "checked" {
		fetchFiles = append(fetchFiles, DocumentFile{Name: "scan.pdf", SHA256: pdf})
	}
	return componentAdmissionRequest{dir: dir, manifestHash: manifest, key: "vn:vbpl:1", snapshot: snapshot, itemRecipe: hash, document: &Document{Key: "vn:vbpl:1", Files: fetchFiles}, fetchHash: hash, inputHash: stage.RecipeHash("extract-components-input", "1", bodyInput, registryHash), selection: &verifiedComponentSelection{Source: source, Detector: trusted, InputHash: bodyInput, FileName: fileName, FileSHA256: fileDigest, Gap: gap, BodyInputsSHA256: componentTestBodyInputsHash(t, canonical)}}
}
