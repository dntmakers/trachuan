package extract

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
)

func (s *Stage) verifyComponentReuse(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	recipe := s.Recipe(run.Snapshot)
	expectedPath := env.Artifacts.Abs(filepath.Join("extract", item.InputHash+"-"+recipe))
	if recipe == "" || recipe != run.Snapshot.Recipes["extract"] || art.InputHash != item.InputHash || filepath.Clean(env.Artifacts.Abs(art.Path)) != filepath.Clean(expectedPath) {
		return fmt.Errorf("component artifact authority mismatch")
	}
	q := store.New(env.DB)
	inventory, err := q.ListExtractInputs(ctx, run.ID)
	if err != nil {
		return fmt.Errorf("list committed fetch inputs: %w", err)
	}
	var committedHash string
	found := false
	for _, input := range inventory {
		if input.ItemKey == item.Key {
			if found || !validSelectionHash(input.Sha256) {
				return fmt.Errorf("invalid or duplicate fetch input")
			}
			found = true
			committedHash = input.Sha256
		}
	}
	request := fetch.ComponentAdmissionRequest{Dir: env.Artifacts.Abs(art.Path), ManifestSHA256: art.SHA256, Key: item.Key, Snapshot: run.Snapshot, ItemRecipe: recipe, InputHash: item.InputHash}
	if !found {
		request.InventoryAbsent = true
		return fetch.VerifyComponentArtifact(request)
	}
	input, err := q.GetExtractInput(ctx, store.GetExtractInputParams{RunID: run.ID, ItemKey: item.Key})
	if err != nil {
		return fmt.Errorf("load committed fetch: %w", err)
	}
	if input.Sha256 != committedHash {
		return stage.Retryable(fmt.Errorf("fetch inventory changed"))
	}
	fetchDir := env.Artifacts.Abs(input.Path)
	members, err := verifiedFetchMembers(fetchDir, input.Sha256)
	if err != nil {
		return err
	}
	row, err := q.GetRunOCRSelection(ctx, store.GetRunOCRSelectionParams{RunID: run.ID, ItemKey: item.Key})
	var initial selection
	if errors.Is(err, pgx.ErrNoRows) {
		initial, _, err = choose(ctx, fetchDir, item.Key)
	} else if err == nil {
		initial, err = selectionFromRowV1(row, input.Sha256)
	}
	if err != nil {
		return fmt.Errorf("read frozen component selection: %w", err)
	}
	bodyHash := observationInputHash(input.Sha256, initial)
	bodyItem := stage.Item{Key: item.Key, InputHash: bodyHash}
	selected, _, ocrData, err := s.resolveFrozenV1(ctx, env, run, bodyItem, input, members)
	if err != nil {
		return err
	}
	detector, err := deriveDetectorInputsV1(selected, ocrData)
	if err != nil {
		return fmt.Errorf("derive component detector: %w", err)
	}
	document, err := fetch.ReadDocument(fetchDir, item.Key)
	if err != nil {
		return fmt.Errorf("read verified fetch document: %w", err)
	}
	choice := &fetch.VerifiedComponentSelection{Source: selected.source, InputHash: bodyHash, Detector: detector}
	if selected.source == "none" {
		choice.Gap = selected.gap
	}
	if selected.source == "ocr" || selected.source == "html_transcription" {
		choice.FileName, choice.FileSHA256 = selected.name, selected.hash
	}
	request.Document, request.FetchSHA256, request.Selection = &document, input.Sha256, choice
	return fetch.VerifyComponentArtifact(request)
}
