package extract

import (
	"archive/zip"
	"bytes"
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

func TestComponentReuse_RegisteredParserAuthority(t *testing.T) {
	ctx := context.Background()
	docxBytes := syntheticComponentDOCX(t)
	fileHash := fmt.Sprintf("%x", sha256.Sum256(docxBytes))
	tree := `{"success":true,"data":[{"id":"n1","level":"Article","title":"Điều 1","content":{"content":"Điều 1<br>Nội dung văn bản"}}]}`
	bundle := headingBundle(t, tree, false)
	if err := os.Mkdir(filepath.Join(bundle, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "files", fileHash), docxBytes, 0600); err != nil {
		t.Fatal(err)
	}
	files := fmt.Sprintf(`[{"name":"attachment.docx","sha256":"%s","size":%d}]`, fileHash, len(docxBytes))
	if err := os.WriteFile(filepath.Join(bundle, "files.json"), []byte(files), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "detail.json"), []byte(`{"data":{"id":"1","docNum":"1"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	artifacts := artifact.Store{Root: componentTestDir(t)}
	fetched, err := artifacts.PublishContent(ctx, "fetch", strings.Repeat("a", 64), func(dir string) error { return os.CopyFS(dir, os.DirFS(bundle)) })
	if err != nil {
		t.Fatal(err)
	}
	fetched.Path = artifacts.Abs(fetched.Path)
	selected, _, err := choose(ctx, fetched.Path, "vn:vbpl:1")
	if err != nil {
		t.Fatal(err)
	}
	detector, err := deriveDetectorInputsV1(selected, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	verified, err := verifiedFetchMembers(fetched.Path, fetched.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := bodyInputsForSelection("vn:vbpl:1", selected, verified, nil)
	if err != nil {
		t.Fatal(err)
	}
	bodyNode := provision{NodeID: "body", Kind: "dieu", Label: "Điều 1", Ordinal: 3, Path: "dieu-1", Text: "Nội dung"}
	body := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: s.BodyRecipeHash(), Inputs: inputs, TextSource: "source_tree", TextComplete: true, Provisions: []provision{bodyNode}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detector}
	bodyBytes, bodyHash, err := body.encode()
	if err != nil {
		t.Fatal(err)
	}
	registry := "- key: 'vn:vbpl:1'\n  number: '1'\n  id: sample\n  file_sha256: '" + fileHash + "'\n  title: Title\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + s.BodyRecipeHash() + "'\n  body_extract_sha256: '" + bodyHash + "'\n"
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	snapshot := stage.Snapshot{ExtractRecordContract: stage.ExtractRecordComponents, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: registry, RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHash(), ParserRecipeSHA256: docx.ParserRecipeSHA256}}
	recipe := s.Recipe(snapshot)
	snapshot.Recipes = map[string]string{"extract": recipe}
	item := stage.Item{Key: "vn:vbpl:1", InputHash: stage.RecipeHash("extract-components-input", "1", fetched.SHA256, registryHash)}
	units, err := docx.ReadAppendix(ctx, bytes.NewReader(docxBytes), int64(len(docxBytes)), "sample", "Title", fileHash)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 3 || units[1].Anchor != "appendix-sample/doan-2" || units[2].Text != "x | y" {
		t.Fatalf("unexpected parser output: %+v", units)
	}
	rows := []provision{bodyNode}
	metadata := map[string]any{"body": map[string]any{"component": "body", "text_source": "source_tree", "locator": nil}}
	for i, unit := range units {
		ordinal := i
		if i == 0 {
			ordinal = 4
		}
		var parent *string
		if unit.ParentID != "" {
			id := unit.ParentID
			parent = &id
		}
		rows = append(rows, provision{NodeID: unit.ID, ParentNodeID: parent, Kind: "other", Label: unit.Label, Heading: unit.Heading, Ordinal: ordinal, Path: unit.Anchor, Text: unit.Text})
		entry := map[string]any{"component": "sample", "text_source": "docx", "locator": unit.Locator}
		if unit.Cells != nil {
			entry["cells"] = unit.Cells
		}
		metadata[unit.ID] = entry
	}
	text := map[string]any{"text_source": "mixed", "text_complete": true, "detector_inputs": detector, "components": map[string]any{"body": map[string]any{"text_source": "source_tree", "text_complete": true, "recipe_sha256": s.BodyRecipeHash(), "extract_sha256": bodyHash, "gap_kinds": []any{}}, "appendices": []any{map[string]any{"id": "sample", "file_sha256": fileHash, "parser_recipe_sha256": docx.ParserRecipeSHA256, "state": "served", "text_complete": true, "unit_count": len(units)}}, "provisions": metadata}}
	textBytes, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	rowBytes, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	art, err := artifacts.Publish(ctx, "extract", item.InputHash, recipe, func(dir string) error {
		for name, data := range map[string][]byte{"body.json": bodyBytes, "text.json": textBytes, "provisions.json": rowBytes, "report.json": []byte("[]")} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	env := stage.Env{DB: processFixtureDB(t, fetched), Artifacts: artifacts}
	run := stage.Run{ID: 1, Snapshot: snapshot}
	if err = s.VerifyReuse(ctx, env, run, item, art); err != nil {
		t.Fatalf("valid registered reuse: %v", err)
	}
	badRows := append([]provision(nil), rows...)
	badRows[2], badRows[3] = badRows[3], badRows[2]
	badRowBytes, err := json.Marshal(badRows)
	if err != nil {
		t.Fatal(err)
	}
	other := artifact.Store{Root: componentTestDir(t)}
	badArt, err := other.Publish(ctx, "extract", item.InputHash, recipe, func(dir string) error {
		for name, data := range map[string][]byte{"body.json": bodyBytes, "text.json": textBytes, "provisions.json": badRowBytes, "report.json": []byte("[]")} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	badEnv := stage.Env{DB: processFixtureDB(t, fetched), Artifacts: other}
	if err = s.VerifyReuse(ctx, badEnv, run, item, badArt); err == nil {
		t.Fatal("accepted reordered parser units")
	}
	request, err := s.prepareComponentAdmissionV1(ctx, badEnv, run, item, badArt)
	if err != nil {
		t.Fatal(err)
	}
	writeValid := func(dir string) error {
		for name, data := range map[string][]byte{"body.json": bodyBytes, "text.json": textBytes, "provisions.json": rowBytes, "report.json": []byte("[]")} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	}
	validate := func(dir, manifest string) error {
		request.Dir, request.ManifestSHA256 = dir, manifest
		return fetch.VerifyComponentArtifact(ctx, request)
	}
	if _, err = other.PublishValidated(ctx, "extract", item.InputHash, recipe, writeValid, validate); err == nil {
		t.Fatal("adopted inconsistent existing winner")
	}
	if _, err = artifact.ReadVerifiedFile(other.Abs(badArt.Path), "provisions.json", badArt.SHA256, 256<<20); err != nil {
		t.Fatalf("existing winner changed: %v", err)
	}
	testUnreadableComponentReuse(t, s, bundle, bodyBytes, bodyHash, bodyNode, detector)
	if err = os.WriteFile(filepath.Join(fetched.Path, "files", fileHash), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.VerifyReuse(ctx, env, run, item, art); err == nil {
		t.Fatal("accepted corrupted fetch member")
	}
}

func testUnreadableComponentReuse(t *testing.T, s *Stage, bundle string, bodyBytes []byte, bodyHash string, bodyNode provision, detector detectorInputsV1) {
	t.Helper()
	ctx := context.Background()
	data := []byte("invalid synthetic DOCX")
	fileHash := fmt.Sprintf("%x", sha256.Sum256(data))
	copyDir := componentTestDir(t)
	if err := os.CopyFS(copyDir, os.DirFS(bundle)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(copyDir, "files", fileHash), data, 0600); err != nil {
		t.Fatal(err)
	}
	files := fmt.Sprintf(`[{"name":"bad.docx","sha256":"%s","size":%d}]`, fileHash, len(data))
	if err := os.WriteFile(filepath.Join(copyDir, "files.json"), []byte(files), 0600); err != nil {
		t.Fatal(err)
	}
	artifacts := artifact.Store{Root: componentTestDir(t)}
	fetched, err := artifacts.PublishContent(ctx, "fetch", strings.Repeat("a", 64), func(dir string) error { return os.CopyFS(dir, os.DirFS(copyDir)) })
	if err != nil {
		t.Fatal(err)
	}
	fetched.Path = artifacts.Abs(fetched.Path)
	registry := "- key: 'vn:vbpl:1'\n  number: '1'\n  id: sample\n  file_sha256: '" + fileHash + "'\n  title: Title\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + s.BodyRecipeHash() + "'\n  body_extract_sha256: '" + bodyHash + "'\n"
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	snapshot := stage.Snapshot{ExtractRecordContract: stage.ExtractRecordComponents, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: registry, RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHash(), ParserRecipeSHA256: docx.ParserRecipeSHA256}}
	recipe := s.Recipe(snapshot)
	snapshot.Recipes = map[string]string{"extract": recipe}
	item := stage.Item{Key: "vn:vbpl:1", InputHash: stage.RecipeHash("extract-components-input", "1", fetched.SHA256, registryHash)}
	text := map[string]any{"text_source": "source_tree", "text_complete": false, "detector_inputs": detector, "components": map[string]any{"body": map[string]any{"text_source": "source_tree", "text_complete": true, "recipe_sha256": s.BodyRecipeHash(), "extract_sha256": bodyHash, "gap_kinds": []any{}}, "appendices": []any{map[string]any{"id": "sample", "file_sha256": fileHash, "parser_recipe_sha256": docx.ParserRecipeSHA256, "state": "unreadable", "text_complete": false, "unit_count": 0}}, "provisions": map[string]any{"body": map[string]any{"component": "body", "text_source": "source_tree", "locator": nil}}}}
	textBytes, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	rowBytes, err := json.Marshal([]provision{bodyNode})
	if err != nil {
		t.Fatal(err)
	}
	report, err := json.Marshal([]stage.Gap{{Kind: "appendix_unreadable", Detail: "appendix:sample:invalid"}})
	if err != nil {
		t.Fatal(err)
	}
	art, err := artifacts.Publish(ctx, "extract", item.InputHash, recipe, func(dir string) error {
		for name, content := range map[string][]byte{"body.json": bodyBytes, "text.json": textBytes, "provisions.json": rowBytes, "report.json": report} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), content, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	env := stage.Env{DB: processFixtureDB(t, fetched), Artifacts: artifacts}
	if err = s.VerifyReuse(ctx, env, stage.Run{ID: 1, Snapshot: snapshot}, item, art); err != nil {
		t.Fatalf("valid unreadable reuse: %v", err)
	}
}

func syntheticComponentDOCX(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p/><w:p><w:r><w:t>A long synthetic paragraph with plenty of text</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>x</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>y</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`,
	} {
		part, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
