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
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func TestComponentReuse_PresentFrozenObservation(t *testing.T) {
	ctx := context.Background()
	bundle, ocr, row, _, _ := processV1Fixture(t)
	if err := os.WriteFile(filepath.Join(bundle, "tree.json"), []byte(`{"success":true,"data":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	artifacts := artifact.Store{Root: componentTestDir(t)}
	fetched, err := artifacts.PublishContent(ctx, "fetch", strings.Repeat("a", 64), func(dir string) error { return os.CopyFS(dir, os.DirFS(bundle)) })
	if err != nil {
		t.Fatal(err)
	}
	fetched.Path = artifacts.Abs(fetched.Path)
	row.RunID, row.ItemKey, row.FetchSha256 = 1, "vn:vbpl:1", &fetched.SHA256
	selected, err := selectionFromRowV1(row, fetched.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	bodyInput := observationInputHash(fetched.SHA256, selected)
	s := New().WithOCR(ocr, []string{"engine"}, "checker")
	env := stage.Env{DB: processFixtureDBWithRow(t, fetched, &row), Artifacts: artifacts}
	run := stage.Run{ID: 1}
	input := store.GetExtractInputRow{Path: fetched.Path, Sha256: fetched.SHA256}
	fetchMembers, err := verifiedFetchMembers(fetched.Path, fetched.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	selected, _, ocrData, err := s.resolveFrozenV1(ctx, env, run, stage.Item{Key: row.ItemKey, InputHash: bodyInput}, input, fetchMembers)
	if err != nil {
		t.Fatal(err)
	}
	detector, err := deriveDetectorInputsV1(selected, ocrData)
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte("[]")))
	snapshot := stage.Snapshot{ExtractRecordContract: stage.ExtractRecordComponents, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: "[]", RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHash(), ParserRecipeSHA256: hash}}
	recipe := s.Recipe(snapshot)
	snapshot.Recipes = map[string]string{"extract": recipe}
	run.Snapshot = snapshot
	item := stage.Item{Key: row.ItemKey, InputHash: stage.RecipeHash("extract-components-input", "1", bodyInput, registryHash)}
	inputs, err := bodyInputsForSelection(item.Key, selected, fetchMembers, nil)
	if err != nil {
		t.Fatal(err)
	}
	body := bodyExtract{Version: 1, Key: item.Key, RecipeSHA256: s.BodyRecipeHash(), Inputs: inputs, TextSource: "none", Provisions: []provision{}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detector}
	bodyBytes, bodyDigest, err := body.encode()
	if err != nil {
		t.Fatal(err)
	}
	textBytes, err := marshalV1TextRecordWithInputs(&textRecord{TextSource: "none", Gap: "ocr_rejected"}, selected, detector)
	if err != nil {
		t.Fatal(err)
	}
	var text map[string]any
	if err = json.Unmarshal(textBytes, &text); err != nil {
		t.Fatal(err)
	}
	text["text_complete"] = false
	text["components"] = map[string]any{"body": map[string]any{"text_source": "none", "text_complete": false, "recipe_sha256": s.BodyRecipeHash(), "extract_sha256": bodyDigest, "gap_kinds": []any{}}, "appendices": []any{}, "provisions": map[string]any{}}
	textBytes, err = json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	art, err := artifacts.Publish(ctx, "extract", item.InputHash, recipe, func(dir string) error {
		for name, data := range map[string][]byte{"body.json": bodyBytes, "text.json": textBytes, "provisions.json": []byte("[]"), "report.json": []byte("[]")} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.VerifyReuse(ctx, env, run, item, art); err != nil {
		t.Fatalf("valid present reuse: %v", err)
	}
	if len(body.Inputs.Candidates) == 0 {
		t.Fatal("fixture lacks consulted candidate")
	}
	foundTree := false
	for _, member := range body.Inputs.Members {
		if member.Role == "tree" {
			foundTree = true
		}
	}
	if !foundTree {
		t.Fatal("fixture lacks consulted tree")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*bodyInputs)
	}{
		{"omitted candidate", func(v *bodyInputs) { v.Candidates = []bodyInputMember{} }},
		{"omitted tree", func(v *bodyInputs) {
			kept := make([]bodyInputMember, 0, len(v.Members))
			for _, member := range v.Members {
				if member.Role != "tree" {
					kept = append(kept, member)
				}
			}
			v.Members = kept
		}},
		{"forged metadata", func(v *bodyInputs) {
			v.Members = append([]bodyInputMember{{Role: "metadata", SourceName: "detail.json", Fields: map[string]any{"Number": "old"}}}, v.Members...)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forgedRecord := body
			forgedRecord.Inputs.Members = append([]bodyInputMember{}, body.Inputs.Members...)
			forgedRecord.Inputs.Candidates = append([]bodyInputMember{}, body.Inputs.Candidates...)
			tc.mutate(&forgedRecord.Inputs)
			forgedBody, forgedDigest, encodeErr := forgedRecord.encode()
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			text["components"].(map[string]any)["body"].(map[string]any)["extract_sha256"] = forgedDigest
			forgedText, encodeErr := json.Marshal(text)
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			other := artifact.Store{Root: componentTestDir(t)}
			forgedArt, publishErr := other.Publish(ctx, "extract", item.InputHash, recipe, func(dir string) error {
				for name, data := range map[string][]byte{"body.json": forgedBody, "text.json": forgedText, "provisions.json": []byte("[]"), "report.json": []byte("[]")} {
					if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
						return writeErr
					}
				}
				return nil
			})
			if publishErr != nil {
				t.Fatal(publishErr)
			}
			forgedEnv := stage.Env{DB: processFixtureDBWithRow(t, fetched, &row), Artifacts: other}
			if reuseErr := s.VerifyReuse(ctx, forgedEnv, run, item, forgedArt); reuseErr == nil {
				t.Fatal("accepted forged body inputs")
			}
		})
	}
	row.CheckerID = new(string)
	*row.CheckerID = "different"
	forged := stage.Env{DB: processFixtureDBWithRow(t, fetched, &row), Artifacts: artifacts}
	if err = s.VerifyReuse(ctx, forged, run, item, art); err == nil {
		t.Fatal("accepted changed frozen selection")
	}
}

func TestComponentReuse_AbsentInventory(t *testing.T) {
	ctx := context.Background()
	s := New()
	hash := strings.Repeat("a", 64)
	registry := "- key: 'vn:vbpl:1'\n  number: '1'\n  id: a\n  file_sha256: '" + hash + "'\n  title: Appendix\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + hash + "'\n  body_extract_sha256: '" + hash + "'\n"
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	snapshot := stage.Snapshot{ExtractRecordContract: stage.ExtractRecordComponents, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: registry, RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHash(), ParserRecipeSHA256: hash}}
	recipe := s.Recipe(snapshot)
	snapshot.Recipes = map[string]string{"extract": recipe}
	item := stage.Item{Key: "vn:vbpl:1", InputHash: stage.RecipeHash("extract-components-absent-input", "1", "vn:vbpl:1", registryHash)}
	body := bodyExtract{Version: 1, Key: item.Key, RecipeSHA256: s.BodyRecipeHash(), Inputs: bodyInputs{Members: []bodyInputMember{}, Candidates: []bodyInputMember{}}, TextSource: "none", Provisions: []provision{}, Locators: map[string]string{}, Gaps: []stage.Gap{}, DetectorInputs: detectorInputsV1{Version: 1, OCRCheck: fetch.OCRCheckObservation{State: "not_selected"}, TreeTranscription: fetch.TreeTranscriptionV1{State: "no_pair"}}}
	bodyBytes, bodyHash, err := body.encode()
	if err != nil {
		t.Fatal(err)
	}
	text := map[string]any{"text_source": "none", "text_complete": false, "detector_inputs": body.DetectorInputs, "components": map[string]any{"body": map[string]any{"text_source": "none", "text_complete": false, "recipe_sha256": s.BodyRecipeHash(), "extract_sha256": bodyHash, "gap_kinds": []any{}}, "appendices": []any{map[string]any{"id": "a", "file_sha256": hash, "parser_recipe_sha256": hash, "state": "stale", "text_complete": false, "unit_count": 0}}, "provisions": map[string]any{}}}
	textBytes, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	report, err := json.Marshal([]stage.Gap{{Kind: "appendix_registration_stale", Detail: "appendix:a:missing"}})
	if err != nil {
		t.Fatal(err)
	}
	artifacts := artifact.Store{Root: componentTestDir(t)}
	art, err := artifacts.Publish(ctx, "extract", item.InputHash, recipe, func(dir string) error {
		for name, data := range map[string][]byte{"body.json": bodyBytes, "text.json": textBytes, "provisions.json": []byte("[]"), "report.json": report} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	env := stage.Env{DB: processFixtureDB(t, artifact.Result{}), Artifacts: artifacts}
	run := stage.Run{ID: 1, Snapshot: snapshot}
	if err = s.VerifyReuse(ctx, env, run, item, art); err != nil {
		t.Fatalf("valid absent reuse: %v", err)
	}
	unbound := art
	unbound.Path = filepath.Join(artifacts.Root, "unbound")
	if err = os.CopyFS(unbound.Path, os.DirFS(artifacts.Abs(art.Path))); err != nil {
		t.Fatal(err)
	}
	if err = s.VerifyReuse(ctx, env, run, item, unbound); err == nil {
		t.Fatal("accepted artifact outside recipe-bound path")
	}
	present := stage.Env{DB: processFixtureDB(t, artifact.Result{SHA256: hash}), Artifacts: artifacts}
	if err = s.VerifyReuse(ctx, present, run, item, art); err == nil {
		t.Fatal("accepted absent artifact with committed fetch")
	}
}
