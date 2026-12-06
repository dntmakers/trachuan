package extract

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/docx"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
)

func TestComponentWriter_V2SelectedTextKeepsV1PayloadBytes(t *testing.T) {
	detector := detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "not_selected"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}
	selected := selection{source: "html_transcription"}
	record := &textRecord{TextSource: selected.source, FileName: "1_content.html", SHA256: strings.Repeat("a", 64)}
	want, err := marshalV1TextRecordWithInputs(record, selected, detector)
	if err != nil {
		t.Fatal(err)
	}
	got, err := marshalComponentSelectedText(record, selected, detector)
	if err != nil || string(got) != string(want) {
		t.Fatalf("got=%s want=%s err=%v", got, want, err)
	}
}

func TestComponentWriter_V2SelectedEmpty(t *testing.T) {
	s := New()
	snapshot := componentWriterSnapshot(t, s, "[]")
	snapshot.ExtractRecordContract = stage.ExtractRecordComponentsV2
	snapshot.DOCXAppendices.BodyRecipeSHA256 = s.BodyRecipeHashV2()
	snapshot.Recipes["extract"] = s.Recipe(snapshot)
	detector := detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "not_selected"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}
	body := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: s.BodyRecipeHashV2(), Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}}, TextSource: "none", Provisions: []provision{}, Locators: map[string]string{}, Gaps: []stage.Gap{{Kind: "no_tree"}}, DetectorInputs: detector}
	record := &textRecord{TextSource: "html_transcription", FileName: "1_content.html", SHA256: strings.Repeat("a", 64)}
	bodyText, err := marshalV1TextRecordWithInputs(record, selection{source: "html_transcription"}, detector)
	if err != nil {
		t.Fatal(err)
	}
	members, err := s.serializeComponentBody(snapshot, body, bodyText)
	if err != nil {
		t.Fatal(err)
	}
	var text struct {
		Selected string `json:"selected_text_source"`
		Source   string `json:"text_source"`
	}
	if err = json.Unmarshal(members.Text, &text); err != nil || text.Selected != "html_transcription" || text.Source != "none" {
		t.Fatalf("text=%s err=%v", members.Text, err)
	}
}

func TestComponentWriter_BodyOnlyAdmission(t *testing.T) {
	s := New()
	snapshot := componentWriterSnapshot(t, s, "[]")
	detector := detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "not_selected"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}
	body := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: s.BodyRecipeHash(), Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}}, TextSource: "source_tree", TextComplete: false, Provisions: []provision{{NodeID: "n1", Kind: "dieu", Ordinal: 1, Path: "dieu-1", Text: "<sample>\n&"}}, Locators: map[string]string{"n1": "location"}, Gaps: []stage.Gap{{Kind: "table_text", Detail: "synthetic"}}, DetectorInputs: detector}
	bodyText, err := marshalV1TextRecordWithInputs(nil, selection{source: "source_tree"}, detector)
	if err != nil {
		t.Fatal(err)
	}
	members, err := s.serializeComponentBody(snapshot, body, bodyText)
	if err != nil {
		t.Fatal(err)
	}
	canonicalBody, digest, err := body.encode()
	if err != nil {
		t.Fatal(err)
	}
	if string(members.Body) != string(canonicalBody) {
		t.Fatal("body identity changed")
	}
	var text struct {
		Components struct {
			Body struct {
				ExtractSHA256 string   `json:"extract_sha256"`
				GapKinds      []string `json:"gap_kinds"`
			} `json:"body"`
		} `json:"components"`
	}
	if err = json.Unmarshal(members.Text, &text); err != nil || text.Components.Body.ExtractSHA256 != digest || len(text.Components.Body.GapKinds) != 1 || text.Components.Body.GapKinds[0] != "table_text" {
		t.Fatalf("body metadata=%+v err=%v", text, err)
	}
	fetchHash := strings.Repeat("a", 64)
	inputs, err := canonicalBodyObject(body.Inputs)
	if err != nil {
		t.Fatal(err)
	}
	input := stage.RecipeHash("extract-components-input", "1", fetchHash, snapshot.DOCXAppendices.RegistrySHA256)
	req := fetch.ComponentAdmissionRequest{Key: body.Key, Snapshot: snapshot, ItemRecipe: snapshot.Recipes["extract"], InputHash: input, Document: &fetch.Document{Key: body.Key}, FetchSHA256: fetchHash, Selection: &fetch.VerifiedComponentSelection{Source: "source_tree", InputHash: fetchHash, Detector: detector, BodyInputsSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(inputs)))}}
	checkComponentBudgetBoundary(t, members, func(limit int64) (componentArtifact, error) {
		return s.serializeComponentBodyLimited(snapshot, body, bodyText, limit)
	})
	publishComponentFixture(t, members, req)
}

func TestComponentWriter_RejectsInvalidBody(t *testing.T) {
	s := New()
	detector := detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "not_selected"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}
	base := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: s.BodyRecipeHash(), Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}}, TextSource: "source_tree", Provisions: []provision{{NodeID: "n1", Kind: "dieu", Ordinal: 1}}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detector}
	bodyText, err := marshalV1TextRecordWithInputs(nil, selection{source: "source_tree"}, detector)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*bodyExtract)
	}{
		{"missing nodes", func(body *bodyExtract) { body.Provisions = []provision{} }},
		{"duplicate node", func(body *bodyExtract) { body.Provisions = append(body.Provisions, body.Provisions[0]) }},
		{"orphan locator", func(body *bodyExtract) { body.Locators = map[string]string{"other": "x"} }},
		{"empty gap kind", func(body *bodyExtract) { body.Gaps = []stage.Gap{{Kind: ""}} }},
		{"appendix gap in body", func(body *bodyExtract) { body.Gaps = []stage.Gap{{Kind: "appendix_unreadable"}} }},
		{"invalid ordinal", func(body *bodyExtract) { body.Provisions[0].Ordinal = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := base
			body.Provisions = append([]provision{}, base.Provisions...)
			tc.mutate(&body)
			result, serializeErr := s.serializeComponentBody(componentWriterSnapshot(t, s, "[]"), body, bodyText)
			if serializeErr == nil || len(result.Text)+len(result.Body)+len(result.Provisions)+len(result.Report) != 0 {
				t.Fatalf("accepted invalid body: %v", serializeErr)
			}
		})
	}
	legacy := stage.Snapshot{ExtractRecordContract: stage.ExtractRecordV1}
	if _, err = s.serializeComponentBody(legacy, base, bodyText); err == nil {
		t.Fatal("accepted legacy contract")
	}
	mismatched := componentWriterSnapshot(t, s, "[]")
	mismatched.Recipes["extract"] = strings.Repeat("a", 64)
	if _, err = s.serializeComponentBody(mismatched, base, bodyText); err == nil {
		t.Fatal("accepted recipe unrelated to frozen declaration")
	}
}

func TestComponentWriter_AbsentAdmission(t *testing.T) {
	s := New()
	hash := strings.Repeat("a", 64)
	registry := "- key: 'vn:vbpl:1'\n  number: '1'\n  id: a\n  file_sha256: '" + hash + "'\n  title: Appendix\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + hash + "'\n  body_extract_sha256: '" + hash + "'\n"
	snapshot := componentWriterSnapshot(t, s, registry)
	members, err := s.serializeAbsentComponent(snapshot, "vn:vbpl:1")
	if err != nil {
		t.Fatal(err)
	}
	var gaps []stage.Gap
	if err = json.Unmarshal(members.Report, &gaps); err != nil || len(gaps) != 1 || gaps[0].Kind != "appendix_registration_stale" || !strings.HasPrefix(gaps[0].Detail, "appendix:a:") {
		t.Fatalf("report=%s err=%v", members.Report, err)
	}
	input := stage.RecipeHash("extract-components-absent-input", "1", "vn:vbpl:1", snapshot.DOCXAppendices.RegistrySHA256)
	req := fetch.ComponentAdmissionRequest{Key: "vn:vbpl:1", Snapshot: snapshot, ItemRecipe: snapshot.Recipes["extract"], InputHash: input, InventoryAbsent: true}
	checkComponentBudgetBoundary(t, members, func(limit int64) (componentArtifact, error) {
		return s.serializeAbsentComponentLimited(snapshot, "vn:vbpl:1", limit)
	})
	publishComponentFixture(t, members, req)
	if _, err = s.serializeAbsentComponent(snapshot, "vn:vbpl:2"); err == nil {
		t.Fatal("accepted unregistered absent key")
	}
}

func TestComponentWriter_AbsentMultipleRegistrations(t *testing.T) {
	s := New()
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	registry := "- key: 'vn:chinhphu:1'\n  number: '1'\n  id: a\n  file_sha256: '" + a + "'\n  title: Appendix\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + a + "'\n  body_extract_sha256: '" + a + "'\n"
	second := strings.Replace(registry, "  id: a\n", "  id: b\n", 1)
	second = strings.Replace(second, "  file_sha256: '"+a+"'", "  file_sha256: '"+b+"'", 1)
	snapshot := componentWriterSnapshot(t, s, registry+second)
	members, err := s.serializeAbsentComponent(snapshot, "vn:chinhphu:1")
	if err != nil {
		t.Fatal(err)
	}
	var gaps []stage.Gap
	if err = json.Unmarshal(members.Report, &gaps); err != nil || len(gaps) != 2 || !strings.HasPrefix(gaps[0].Detail, "appendix:a:") || !strings.HasPrefix(gaps[1].Detail, "appendix:b:") {
		t.Fatalf("report=%s err=%v", members.Report, err)
	}
	input := stage.RecipeHash("extract-components-absent-input", "1", "vn:chinhphu:1", snapshot.DOCXAppendices.RegistrySHA256)
	publishComponentFixture(t, members, fetch.ComponentAdmissionRequest{Key: "vn:chinhphu:1", Snapshot: snapshot, ItemRecipe: snapshot.Recipes["extract"], InputHash: input, InventoryAbsent: true})
}

func componentWriterSnapshot(t *testing.T, s *Stage, registry string) stage.Snapshot {
	t.Helper()
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	snapshot := stage.Snapshot{ExtractRecordContract: stage.ExtractRecordComponents, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: registry, RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHash(), ParserRecipeSHA256: docx.ParserRecipeSHA256}}
	snapshot.Recipes = map[string]string{"extract": s.Recipe(snapshot)}
	return snapshot
}

func componentTestDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func publishComponentFixture(t *testing.T, members componentArtifact, req fetch.ComponentAdmissionRequest) {
	t.Helper()
	ctx := context.Background()
	store := artifact.Store{Root: componentTestDir(t)}
	write := func(dir string) error {
		for name, data := range map[string][]byte{"text.json": members.Text, "body.json": members.Body, "provisions.json": members.Provisions, "report.json": members.Report} {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				return err
			}
		}
		return nil
	}
	validate := func(dir, hash string) error {
		req.Dir, req.ManifestSHA256 = dir, hash
		return fetch.VerifyComponentArtifact(ctx, req)
	}
	art, err := store.PublishValidated(ctx, "extract", req.InputHash, req.ItemRecipe, write, validate)
	if err != nil || art.Adopted {
		t.Fatalf("publish=%+v err=%v", art, err)
	}
	again, err := store.PublishValidated(ctx, "extract", req.InputHash, req.ItemRecipe, write, validate)
	if err != nil || !again.Adopted {
		t.Fatalf("adoption=%+v err=%v", again, err)
	}
}
