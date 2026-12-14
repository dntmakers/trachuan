package ocr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func testSealOpenAIActivation(t *testing.T, l *ledger, reg *registry.Registry, cap registry.OCRCap, visionKey, checkKey, checkDigest, activation string) {
	t.Helper()
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	source, err := releaseverify.OpenPrivateDirectory(filepath.Join(l.work, "ocr"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = source.Close() }()
	output, err := releaseverify.OpenPrivateDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	row := captureRow{SchemaVersion: 1, Code: cap.Code, Version: cap.Version, PDFSHA256: cap.SourceSHA256, Vision: captureStatus{Status: "invalid"}, Checker: captureStatus{Status: "verified", ManifestSHA256: &checkDigest}, visionKey: visionKey, checkKey: checkKey}
	refs, err := sealCapture([]captureRow{row}, source, l.file, liveApprovalReader(l.work), output)
	if err != nil {
		t.Fatal(err)
	}
	path := "ocr/activation/" + activation + ".json"
	if _, ok := refs[path]; !ok {
		t.Fatalf("activation not bound: %s", path)
	}
	if _, err = os.Stat(filepath.Join(root, path)); err != nil {
		t.Fatal(err)
	}
	sealedReg := &registry.Registry{ParserTable: parse.Default(), OCRProviderTerms: reg.OCRProviderTerms, Frameworks: []registry.Framework{{
		Code: cap.Code, Version: cap.Version, Parser: "parser",
		OCR: &registry.OCR{SchemaVersion: 2, Source: "input.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{
			{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID},
			{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID},
		}}, Files: []registry.File{{Path: "input.pdf", Role: "text", Format: "pdf", SHA256: cap.SourceSHA256}},
	}}}
	bound := testSealedBindings(t, root)
	var debit ledgerRecord
	for _, record := range l.records {
		if record.Kind == "openai" {
			debit = record
			break
		}
	}
	data, err := os.ReadFile(filepath.Join(l.work, "ocr", "activation", activation+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var measurement openAIActivation
	if err = json.Unmarshal(data, &measurement); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*openAIActivation){
		"recipe":     func(a *openAIActivation) { a.RecipeSHA256 = strings.Repeat("a", 64) },
		"page count": func(a *openAIActivation) { a.PageCount++ },
	} {
		t.Run("seal invalid "+name, func(t *testing.T) {
			changed := measurement
			change(&changed)
			encoded, digest, encodeErr := encodeOpenAIActivation(changed)
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			file := filepath.Join(l.work, "ocr", "activation", digest+".json")
			if writeErr := os.WriteFile(file, encoded, 0600); writeErr != nil {
				t.Fatal(writeErr)
			}
			defer func() { _ = os.Remove(file) }()
			bad := debit
			bad.ActivationSHA256 = digest
			if sealErr := sealActivation(source, output, bad, refs); sealErr == nil {
				t.Fatal("sealed invalid activation")
			}
		})
	}
	sealed := sealedFileReader{root: root, bound: bound}
	if err = verifySealedOpenAIDebit(sealed, debit); err != nil {
		t.Fatalf("valid sealed debit: %v", err)
	}
	debit.AdmittedInputTokens++
	if err = verifySealedOpenAIDebit(sealed, debit); err == nil {
		t.Fatal("accepted incorrect sealed admission bound")
	}
	checks, err := VerifyReplay(root, sealedReg, bound)
	if err != nil || checks[EditionKey{Code: cap.Code, Version: cap.Version}] == nil {
		t.Fatalf("replay OpenAI selection: %v", err)
	}
	vision, err := readBundle(l.work, "vision", visionKey)
	if err != nil {
		t.Fatal(err)
	}
	visionDigest := hashLine(vision.Manifest)
	fullRoot := filepath.Join(root, "full")
	if err = os.Mkdir(fullRoot, 0700); err != nil {
		t.Fatal(err)
	}
	fullOutput, err := releaseverify.OpenPrivateDirectory(fullRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fullOutput.Close() }()
	row.Vision = captureStatus{Status: "verified", ManifestSHA256: &visionDigest}
	if _, err = sealCapture([]captureRow{row}, source, l.file, liveApprovalReader(l.work), fullOutput); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyReplay(fullRoot, sealedReg, testSealedBindings(t, fullRoot)); err != nil {
		t.Fatalf("replay verified Vision and OpenAI: %v", err)
	}
	checkers := sealedReg.Frameworks[0].OCR.Checkers
	sealedReg.Frameworks[0].OCR.Checkers = checkers[:1]
	if _, err = VerifyReplay(root, sealedReg, bound); err == nil {
		t.Fatal("replay accepted checker absent from registry")
	}
	sealedReg.Frameworks[0].OCR.Checkers = checkers
	sealedActivation, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(root, path)); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyReplay(root, sealedReg, bound); err == nil {
		t.Fatal("replay accepted missing activation")
	}
	if err = os.WriteFile(filepath.Join(root, path), sealedActivation, 0600); err != nil {
		t.Fatal(err)
	}
	delete(bound, path)
	if _, err = VerifyReplay(root, sealedReg, bound); err == nil {
		t.Fatal("replay accepted unbound activation")
	}
	bound = testSealedBindings(t, root)
	if err = os.WriteFile(filepath.Join(root, path), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	bound[path] = hashLine([]byte("{}"))
	if _, err = VerifyReplay(root, sealedReg, bound); err == nil {
		t.Fatal("replay accepted tampered activation")
	}
}
