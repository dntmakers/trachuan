package extract

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/ocrstore"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func TestBodyExtract_Fixtures(t *testing.T) {
	hash := strings.Repeat("a", 64)
	for _, hasOCR := range []bool{false, true} {
		name := "body-no-ocr.json"
		record := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: hash, Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}}, TextSource: "none", Provisions: []provision{}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "unavailable"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}}
		if hasOCR {
			name = "body-ocr.json"
			record.TextSource = "ocr"
			record.Inputs.OCR = &bodyInputOCR{Engine: "engine", TextSHA256: hash, CheckSHA256: hash}
			pdf := bodyInputMember{Role: "pdf", SourceName: "scan.pdf", Fields: map[string]any{"Name": "scan.pdf", "SHA256": hash}}
			record.Inputs.Candidates = append(record.Inputs.Candidates, pdf)
			pdf.ContentSHA256 = &hash
			record.Inputs.Members = append(record.Inputs.Members, pdf)
			record.DetectorInputs.OCRCheck = fetch.OCRCheckObservation{State: "checked", OCRCheckDetails: &fetch.OCRCheckDetails{PDFSHA256: hash, TextSHA256: hash, ResultSHA256: hash, EngineID: "engine", CheckerID: "checker", SameDocument: true, Verdict: "clean", PageCount: 1, LineCount: 1, Items: []fetch.OCRCheckItem{}}}
		}
		got, digest, err := record.encode()
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Fatalf("%s: got %s, want %s", name, got, want)
		}
		if digest != fmt.Sprintf("%x", sha256.Sum256(want)) {
			t.Fatalf("%s: unexpected digest %s", name, digest)
		}
	}
}

func TestBodyExtract_RejectsInvalidDocumentKey(t *testing.T) {
	hash := strings.Repeat("a", 64)
	record := bodyExtract{Version: 1, Key: "::", RecipeSHA256: hash, Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}}, TextSource: "none", Provisions: []provision{}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "unavailable"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}}
	if _, _, err := record.encode(); err == nil {
		t.Fatal("accepted invalid document key")
	}
}

func TestBodyExtract_RejectsOCRWithoutMatchingMember(t *testing.T) {
	hash := strings.Repeat("a", 64)
	record := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: hash, Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}, OCR: &bodyInputOCR{Engine: "engine", TextSHA256: hash, CheckSHA256: hash}}, TextSource: "ocr", Provisions: []provision{}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "checked", OCRCheckDetails: &fetch.OCRCheckDetails{PDFSHA256: hash, TextSHA256: hash, ResultSHA256: hash, EngineID: "engine", CheckerID: "checker", SameDocument: true, Verdict: "clean", PageCount: 1, LineCount: 1, Items: []fetch.OCRCheckItem{}}}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}}
	if _, _, err := record.encode(); err == nil {
		t.Fatal("accepted OCR without a PDF member")
	}
}

func TestBodyExtract_RejectsInvalidInputEntries(t *testing.T) {
	hash := strings.Repeat("a", 64)
	member := bodyInputMember{Role: "pdf", SourceName: "scan.pdf", Fields: map[string]any{"Name": "scan.pdf", "SHA256": hash}}
	record := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: hash, Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{member, member}}, TextSource: "none", Provisions: []provision{}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "unavailable"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}}
	if _, _, err := record.encode(); err == nil {
		t.Fatal("accepted duplicate candidates")
	}
}

func TestBodyExtract_CanonicalAndRequiredValues(t *testing.T) {
	hash := strings.Repeat("a", 64)
	record := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: hash, Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}}, TextSource: "none", Provisions: []provision{}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "unavailable"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}}
	got, _, err := record.encode()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"detector_inputs":{"ocr_check":{"state":"unavailable"},"tree_transcription":{"state":"no_pair"},"version":1},"gaps":[],"inputs":{"candidates":[],"members":[],"mismatch":null,"ocr":null,"waiver":null},"key":"vn:vbpl:1","locators":{},"provisions":[],"recipe_sha256":"` + hash + `","text_complete":false,"text_source":"none","version":1}`
	if string(got) != want {
		t.Fatalf("canonical bytes = %s, want %s", got, want)
	}
	record.Inputs.Members = nil
	if _, _, err = record.encode(); err == nil {
		t.Fatal("accepted null members")
	}
}

func TestBodyInputs_InventoryWaiverAndMismatch(t *testing.T) {
	hash := strings.Repeat("a", 64)
	pdf := fetch.DocumentFile{Name: "scan.pdf", SHA256: hash}
	inputsFor := func(files []fetch.DocumentFile, key string, waiver *Waiver) string {
		t.Helper()
		selected, err := selectFiles(t.TempDir(), "1", files, absentOCR{})
		if err != nil {
			t.Fatal(err)
		}
		inputs, err := bodyInputsForSelection(key, selected, map[string]string{}, waiver)
		if err != nil {
			t.Fatal(err)
		}
		record := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: hash, Inputs: inputs, TextSource: "none", Provisions: []provision{}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "unavailable"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}}
		_, digest, err := record.encode()
		if err != nil {
			t.Fatal(err)
		}
		return digest
	}
	base := inputsFor([]fetch.DocumentFile{pdf}, "vn:vbpl:1", nil)
	withAppendix := inputsFor([]fetch.DocumentFile{pdf, {Name: "appendix.docx", SHA256: strings.Repeat("b", 64)}}, "vn:vbpl:1", nil)
	if base != withAppendix {
		t.Fatal("appendix changed body inputs")
	}
	withPDF := inputsFor([]fetch.DocumentFile{pdf, {Name: "second.pdf", SHA256: strings.Repeat("b", 64)}}, "vn:vbpl:1", nil)
	if base == withPDF {
		t.Fatal("additional PDF did not change body inputs")
	}
	waiver := &Waiver{Key: "vn:vbpl:1", Reason: "synthetic"}
	if base == inputsFor([]fetch.DocumentFile{pdf}, waiver.Key, waiver) {
		t.Fatal("waiver did not change body inputs")
	}
	mismatch, err := bodyMismatchDigest("vn:vbpl:1", "synthetic mismatch")
	if err != nil {
		t.Fatal(err)
	}
	wantMismatch := fmt.Sprintf("%x", sha256.Sum256([]byte(`{"key":"vn:vbpl:1","reason":"synthetic mismatch"}`)))
	if mismatch.SHA256 != wantMismatch {
		t.Fatalf("mismatch digest = %s, want %s", mismatch.SHA256, wantMismatch)
	}
}

func TestBodyInputs_RejectsMalformedCandidate(t *testing.T) {
	selected := selection{bodyTrace: bodyTrace{pdfs: []fetch.DocumentFile{{Name: "scan.pdf", SHA256: "bad"}}}}
	if _, err := bodyInputsForSelection("vn:vbpl:1", selected, map[string]string{}, nil); err == nil {
		t.Fatal("accepted malformed candidate digest")
	}
}

func TestBodyInputs_RejectsOCRWithoutVerifiedPDF(t *testing.T) {
	hash := strings.Repeat("a", 64)
	selected := selection{hash: hash, name: "scan.pdf", entry: &ocrstore.Entry{Text: store.OcrText{EngineID: "engine", TextSha256: hash}, Check: &store.OcrCheck{ResultSha256: hash}}}
	if _, err := bodyInputsForSelection("vn:vbpl:1", selected, map[string]string{}, nil); err == nil {
		t.Fatal("accepted OCR without a verified PDF member")
	}
}

func TestBodyInputs_VerifiedMembers(t *testing.T) {
	hash := strings.Repeat("a", 64)
	file := fetch.DocumentFile{Name: "1_content.html", SHA256: hash, Size: 12}
	selected := selection{bodyTrace: bodyTrace{tree: true, transcriptions: []fetch.DocumentFile{file}, textRead: []fetch.DocumentFile{file}}}
	inputs, err := bodyInputsForSelection("vn:vbpl:1", selected, map[string]string{"tree.json": hash, "files/" + hash: hash}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs.Members) != 2 || *inputs.Members[0].ContentSHA256 != hash || *inputs.Members[1].ContentSHA256 != hash || inputs.Members[0].Role != "tree" || inputs.Members[1].Role != "transcription" {
		t.Fatalf("members = %+v", inputs.Members)
	}
	if len(inputs.Candidates) != 1 || inputs.Candidates[0].Role != "transcription" || inputs.Candidates[0].ContentSHA256 != nil {
		t.Fatalf("candidates = %+v", inputs.Candidates)
	}
	if _, err = bodyInputsForSelection("vn:vbpl:1", selected, map[string]string{"tree.json": hash}, nil); err == nil {
		t.Fatal("accepted unverified transcription")
	}
}

func TestBodyInputs_CheckedOCRSelection(t *testing.T) {
	for _, tc := range []struct {
		name, result, gap string
		heading           bool
	}{
		{"rejected", `{"same_document":false,"pages":1,"pdf_pages":1,"items":[],"verdict":"rejected"}`, "ocr_rejected", false},
		{"label", `{"same_document":true,"pages":1,"pdf_pages":1,"items":[{"kind":"article_label","page":1,"ocr":"1","pdf":"2","note":"x"}],"verdict":"flagged"}`, "ocr_label_flagged", false},
		{"heading_rejected", `{"same_document":false,"pages":1,"pdf_pages":1,"items":[],"verdict":"rejected"}`, "tree_headings_only", true},
		{"heading_label", `{"same_document":true,"pages":1,"pdf_pages":1,"items":[{"kind":"article_label","page":1,"ocr":"1","pdf":"2","note":"x"}],"verdict":"flagged"}`, "tree_headings_only", true},
		{"heading_unusable", `{"same_document":true,"pages":1,"pdf_pages":1,"items":[],"verdict":"clean"}`, "tree_headings_only", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, ocr, row, _, _ := processV1Fixture(t)
			tree := `{"success":true,"data":[]}`
			if tc.heading {
				tree = bareTree
			}
			if err := os.WriteFile(filepath.Join(dir, "tree.json"), []byte(tree), 0600); err != nil {
				t.Fatal(err)
			}
			row.CheckResult = []byte(tc.result)
			resultHash := fmt.Sprintf("%x", sha256.Sum256(row.CheckResult))
			row.ResultSha256 = &resultHash
			if strings.Contains(tc.result, "article_label") {
				row.Flagged.Int32 = 1
			}
			row.Gap = tc.gap
			if tc.heading {
				source := "source_tree"
				row.TextSource = &source
			}
			frozen, err := selectionFromRowV1(row, *row.FetchSha256)
			if err != nil {
				t.Fatal(err)
			}
			entry := *frozen.entry
			entry.Check.Result = row.CheckResult
			src := fakeOCR{entries: map[string]ocrstore.Entry{*row.PdfSha256: entry}, data: []byte("OCR text\n")}
			fresh, _, err := chooseWithOCR(context.Background(), dir, "vn:vbpl:1", src, []string{"engine"}, "checker")
			if err != nil || fresh.gap != tc.gap {
				t.Fatalf("fresh selection gap=%q err=%v", fresh.gap, err)
			}
			verified := map[string]string{"files/" + *row.PdfSha256: *row.PdfSha256, "tree.json": strings.Repeat("a", 64), "detail.json": strings.Repeat("a", 64)}
			stage := New().WithOCR(ocr, []string{"engine"}, "checker")
			restored, _, _, err := stage.verifyFrozenAuthority(context.Background(), dir, "vn:vbpl:1", *row.FetchSha256, observationInputHash(*row.FetchSha256, frozen), row, verified)
			if err != nil {
				t.Fatal(err)
			}
			for name, selected := range map[string]selection{"fresh": fresh, "frozen": restored} {
				inputs, err := bodyInputsForSelection("vn:vbpl:1", selected, verified, nil)
				if err != nil {
					t.Errorf("%s: %v", name, err)
					continue
				}
				found := false
				for _, member := range inputs.Members {
					if member.Role == "pdf" && member.SourceName == "scan.pdf" && member.ContentSHA256 != nil && *member.ContentSHA256 == *row.PdfSha256 {
						found = true
					}
				}
				if !found || inputs.OCR == nil {
					t.Errorf("%s: missing verified PDF or OCR identity: %+v", name, inputs)
				}
			}
		})
	}
}

func TestBodyRecipeHash_Fixture(t *testing.T) {
	fixture, err := os.ReadFile(filepath.Join("testdata", "body-recipe.bin"))
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%x", sha256.Sum256(fixture))
	if got := New().BodyRecipeHash(); got != want {
		t.Fatalf("recipe hash = %s, want %s", got, want)
	}
}

func TestBodyRecipeHash_AlgorithmAndEngines(t *testing.T) {
	s := New()
	want := stage.RecipeHash("extract-body", "1", "tree/1", "html-transcription/1", "textparse/8", "heading-only/1", "number-mismatch/1", "ocr-store/2", "fetch-document/1", s.engines[0], s.engines[1], s.engines[2], s.checker, "extract-body-record/1")
	if got := s.bodyRecipe().hash(); got != want {
		t.Fatalf("body recipe = %q, want %q", got, want)
	}
}
