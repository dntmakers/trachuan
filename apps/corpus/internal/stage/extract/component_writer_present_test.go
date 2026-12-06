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
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
)

func TestComponentWriter_PresentRegistered(t *testing.T) {
	ctx := context.Background()
	data := componentWriterDOCX(t, "123456789", "|")
	secondData := componentWriterDOCX(t, "abcdefgh", "|&lt;&amp;")
	fileHash := fmt.Sprintf("%x", sha256.Sum256(data))
	secondHash := fmt.Sprintf("%x", sha256.Sum256(secondData))
	tree := `{"success":true,"data":[{"id":"n1","level":"Article","title":"Điều 1","content":{"content":"Điều 1<br>Nội dung"}}]}`
	bundle := headingBundle(t, tree, false)
	if err := os.Mkdir(filepath.Join(bundle, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "files", fileHash), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "files", secondHash), secondData, 0600); err != nil {
		t.Fatal(err)
	}
	files := fmt.Sprintf(`[{"name":"a.docx","sha256":"%s","size":%d},{"name":"c.docx","sha256":"%s","size":%d}]`, fileHash, len(data), secondHash, len(secondData))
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
	verified, err := verifiedFetchMembers(fetched.Path, fetched.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := bodyInputsForSelection("vn:vbpl:1", selected, verified, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	body := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: s.BodyRecipeHash(), Inputs: inputs, TextSource: "source_tree", TextComplete: true, Provisions: []provision{{NodeID: "body", Kind: "dieu", Ordinal: 3, Path: "dieu-1", Text: "body"}}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detector}
	_, bodyHash, err := body.encode()
	if err != nil {
		t.Fatal(err)
	}
	registry := "- key: 'vn:vbpl:1'\n  number: '1'\n  id: a\n  file_sha256: '" + fileHash + "'\n  title: Title\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + s.BodyRecipeHash() + "'\n  body_extract_sha256: '" + bodyHash + "'\n"
	second := strings.Replace(registry, "  id: a\n", "  id: b\n", 1)
	second = strings.Replace(second, "  file_sha256: '"+fileHash+"'", "  file_sha256: '"+strings.Repeat("f", 64)+"'", 1)
	third := strings.Replace(registry, "  id: a\n", "  id: c\n", 1)
	third = strings.Replace(third, "  file_sha256: '"+fileHash+"'", "  file_sha256: '"+secondHash+"'", 1)
	snapshot := componentWriterSnapshot(t, s, registry+second+third)
	bodyText, err := marshalV1TextRecordWithInputs(nil, selected, detector)
	if err != nil {
		t.Fatal(err)
	}
	members, err := s.serializePresentComponents(ctx, snapshot, body, bodyText, fetched.Path, fetched.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	var rows []provision
	if err = json.Unmarshal(members.Provisions, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 7 || rows[1].Ordinal != 4 || rows[2].Ordinal != 1 || rows[2].Path != "appendix-a/doan-2" || rows[3].Ordinal != 2 || rows[3].Path != "appendix-a/bang-1/hang-2" || rows[3].Text != "| | " || rows[4].Ordinal != 5 || rows[4].Path != "appendix-c" || rows[5].Ordinal != 1 || rows[6].Ordinal != 2 {
		t.Fatalf("rows=%+v", rows)
	}
	var text struct {
		Source     string `json:"text_source"`
		Complete   bool   `json:"text_complete"`
		Components struct {
			Appendices []struct {
				State    string `json:"state"`
				Complete bool   `json:"text_complete"`
			} `json:"appendices"`
			Provisions map[string]struct {
				Cells []string `json:"cells"`
			} `json:"provisions"`
		} `json:"components"`
	}
	if err = json.Unmarshal(members.Text, &text); err != nil || text.Source != "mixed" || text.Complete || len(text.Components.Appendices) != 3 || text.Components.Appendices[0].State != "served" || !text.Components.Appendices[0].Complete || text.Components.Appendices[1].State != "stale" || text.Components.Appendices[2].State != "served" || text.Components.Appendices[2].Complete {
		t.Fatalf("text=%s err=%v", members.Text, err)
	}
	cells := text.Components.Provisions[rows[3].NodeID].Cells
	if len(cells) != 2 || cells[0] != "|" || cells[1] != "" {
		t.Fatalf("cells=%q", cells)
	}
	escapedCells := text.Components.Provisions[rows[6].NodeID].Cells
	if len(escapedCells) != 2 || escapedCells[0] != "|<&" || escapedCells[1] != "" {
		t.Fatalf("escaped cells=%q", escapedCells)
	}
	var gaps []stage.Gap
	if err = json.Unmarshal(members.Report, &gaps); err != nil || len(gaps) != 2 || gaps[0].Kind != "appendix_registration_stale" || !strings.HasPrefix(gaps[0].Detail, "appendix:b:") || gaps[1].Kind != "table_text" || !strings.HasPrefix(gaps[1].Detail, "appendix:c:") {
		t.Fatalf("report=%s err=%v", members.Report, err)
	}
	item := stage.Item{Key: body.Key, InputHash: stage.RecipeHash("extract-components-input", "1", fetched.SHA256, snapshot.DOCXAppendices.RegistrySHA256)}
	env := stage.Env{DB: processFixtureDB(t, fetched), Artifacts: artifacts}
	run := stage.Run{ID: 1, Snapshot: snapshot}
	expected := artifact.Result{Path: filepath.Join("extract", item.InputHash+"-"+snapshot.Recipes["extract"]), InputHash: item.InputHash}
	req, err := s.prepareComponentAdmissionV1(ctx, env, run, item, expected)
	if err != nil {
		t.Fatal(err)
	}
	if len(members.Text) <= max(len(members.Body), len(members.Provisions), len(members.Report)) {
		t.Fatal("fixture does not exercise aggregate text budget")
	}
	limit := int64(len(members.Text) - 1)
	singleSnapshot := componentWriterSnapshot(t, s, registry)
	if _, err = s.serializePresentComponentsLimited(ctx, singleSnapshot, body, bodyText, fetched.Path, fetched.SHA256, limit); err != nil {
		t.Fatalf("one valid appendix exceeded aggregate limit: %v", err)
	}
	checkComponentBudgetBoundary(t, members, func(limit int64) (componentArtifact, error) {
		return s.serializePresentComponentsLimited(ctx, snapshot, body, bodyText, fetched.Path, fetched.SHA256, limit)
	})
	publishComponentFixtureInStore(t, members, req, artifacts, s, env, run, item)
	staleRegistry := strings.ReplaceAll(registry+second+third, bodyHash, strings.Repeat("e", 64))
	staleSnapshot := componentWriterSnapshot(t, s, staleRegistry)
	staleMembers, err := s.serializePresentComponents(ctx, staleSnapshot, body, bodyText, fetched.Path, fetched.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	var staleRows []provision
	var staleGaps []stage.Gap
	if err = json.Unmarshal(staleMembers.Provisions, &staleRows); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(staleMembers.Report, &staleGaps); err != nil || len(staleRows) != 1 || len(staleGaps) != 3 {
		t.Fatalf("stale rows=%d gaps=%d err=%v", len(staleRows), len(staleGaps), err)
	}
	for _, gap := range staleGaps {
		if gap.Kind != "appendix_registration_stale" {
			t.Fatalf("unexpected stale gap: %+v", gap)
		}
	}
	staleItem := stage.Item{Key: body.Key, InputHash: stage.RecipeHash("extract-components-input", "1", fetched.SHA256, staleSnapshot.DOCXAppendices.RegistrySHA256)}
	staleRun := stage.Run{ID: 1, Snapshot: staleSnapshot}
	staleExpected := artifact.Result{Path: filepath.Join("extract", staleItem.InputHash+"-"+staleSnapshot.Recipes["extract"]), InputHash: staleItem.InputHash}
	staleRequest, err := s.prepareComponentAdmissionV1(ctx, env, staleRun, staleItem, staleExpected)
	if err != nil {
		t.Fatal(err)
	}
	publishComponentFixtureInStore(t, staleMembers, staleRequest, artifacts, s, env, staleRun, staleItem)
	testComponentWriterUnreadable(t, s, bundle, body, bodyText, bodyHash)
	manifestPath := filepath.Join(fetched.Path, "MANIFEST.sha256")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	oversized := append(manifest, []byte(strings.Repeat("\n", int(fetch.ComponentFetchManifestLimit)))...)
	if err = os.WriteFile(manifestPath, oversized, 0600); err != nil {
		t.Fatal(err)
	}
	v2 := componentWriterSnapshot(t, s, "[]")
	v2.ExtractRecordContract = stage.ExtractRecordComponentsV2
	v2.DOCXAppendices.BodyRecipeSHA256 = s.BodyRecipeHashV2()
	v2.Recipes["extract"] = s.Recipe(v2)
	oversizedHash := fmt.Sprintf("%x", sha256.Sum256(oversized))
	invalidManifest, manifestErr := s.serializePresentComponents(ctx, v2, body, bodyText, fetched.Path, oversizedHash)
	if manifestErr == nil || !strings.Contains(manifestErr.Error(), "manifest exceeds limit") || len(invalidManifest.Text)+len(invalidManifest.Body)+len(invalidManifest.Provisions)+len(invalidManifest.Report) != 0 {
		t.Fatalf("oversized fetch manifest: %v", manifestErr)
	}
	if err = os.WriteFile(manifestPath, manifest, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(fetched.Path, "files", fileHash), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	invalid, err := s.serializePresentComponents(ctx, snapshot, body, bodyText, fetched.Path, fetched.SHA256)
	if err == nil || len(invalid.Text)+len(invalid.Body)+len(invalid.Provisions)+len(invalid.Report) != 0 {
		t.Fatal("accepted corrupt fetch artifact")
	}
}

func testComponentWriterUnreadable(t *testing.T, s *Stage, bundle string, body bodyExtract, bodyText []byte, bodyHash string) {
	t.Helper()
	ctx := context.Background()
	data := []byte("synthetic invalid DOCX")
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
	store := artifact.Store{Root: componentTestDir(t)}
	fetched, err := store.PublishContent(ctx, "fetch", strings.Repeat("a", 64), func(dir string) error { return os.CopyFS(dir, os.DirFS(copyDir)) })
	if err != nil {
		t.Fatal(err)
	}
	fetched.Path = store.Abs(fetched.Path)
	registry := "- key: 'vn:vbpl:1'\n  number: '1'\n  id: a\n  file_sha256: '" + fileHash + "'\n  title: Title\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + s.BodyRecipeHash() + "'\n  body_extract_sha256: '" + bodyHash + "'\n"
	snapshot := componentWriterSnapshot(t, s, registry)
	members, err := s.serializePresentComponents(ctx, snapshot, body, bodyText, fetched.Path, fetched.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	var text struct {
		Components struct {
			Appendices []struct {
				State string `json:"state"`
			} `json:"appendices"`
		} `json:"components"`
	}
	if err = json.Unmarshal(members.Text, &text); err != nil || len(text.Components.Appendices) != 1 || text.Components.Appendices[0].State != "unreadable" {
		t.Fatalf("text=%s err=%v", members.Text, err)
	}
	var gaps []stage.Gap
	if err = json.Unmarshal(members.Report, &gaps); err != nil || len(gaps) != 1 || gaps[0].Kind != "appendix_unreadable" {
		t.Fatalf("report=%s err=%v", members.Report, err)
	}
	item := stage.Item{Key: body.Key, InputHash: stage.RecipeHash("extract-components-input", "1", fetched.SHA256, snapshot.DOCXAppendices.RegistrySHA256)}
	env := stage.Env{DB: processFixtureDB(t, fetched), Artifacts: store}
	run := stage.Run{ID: 1, Snapshot: snapshot}
	expected := artifact.Result{Path: filepath.Join("extract", item.InputHash+"-"+snapshot.Recipes["extract"]), InputHash: item.InputHash}
	req, err := s.prepareComponentAdmissionV1(ctx, env, run, item, expected)
	if err != nil {
		t.Fatal(err)
	}
	publishComponentFixtureInStore(t, members, req, store, s, env, run, item)
}

func publishComponentFixtureInStore(t *testing.T, members componentArtifact, req fetch.ComponentAdmissionRequest, store artifact.Store, s *Stage, env stage.Env, run stage.Run, item stage.Item) {
	t.Helper()
	ctx := context.Background()
	write := func(dir string) error {
		for name, data := range map[string][]byte{"text.json": members.Text, "body.json": members.Body, "provisions.json": members.Provisions, "report.json": members.Report} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	}
	validate := func(dir, hash string) error {
		req.Dir, req.ManifestSHA256 = dir, hash
		return fetch.VerifyComponentArtifact(ctx, req)
	}
	art, err := store.PublishValidated(ctx, "extract", item.InputHash, run.Snapshot.Recipes["extract"], write, validate)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.VerifyReuse(ctx, env, run, item, art); err != nil {
		t.Fatalf("reuse: %v", err)
	}
	again, err := store.PublishValidated(ctx, "extract", item.InputHash, run.Snapshot.Recipes["extract"], write, validate)
	if err != nil || !again.Adopted {
		t.Fatalf("adoption=%+v err=%v", again, err)
	}
}

func componentWriterDOCX(t *testing.T, paragraph, cellXML string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p/><w:p><w:r><w:t>123456789</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p/></w:tc></w:tr><w:tr><w:tc><w:p><w:r><w:t>|</w:t></w:r></w:p></w:tc><w:tc><w:p/></w:tc></w:tr></w:tbl></w:body></w:document>`,
	} {
		if name == "word/document.xml" {
			content = strings.Replace(content, "123456789", paragraph, 1)
			content = strings.Replace(content, "<w:t>|</w:t>", "<w:t>"+cellXML+"</w:t>", 1)
		}
		part, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
