package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/pdftext"
	"danny.vn/trachuan/internal/releaseverify"
)

func PrepareVision(ctx context.Context, work string, reg *registry.Registry, cap registry.OCRCap, termsID string, images *RenderedVisionPages, maxPages int, maxUSD int64, retry bool) error {
	if images == nil {
		return errors.New("invalid current render")
	}
	home, err := accountHome()
	if err != nil {
		return err
	}
	managed, err := managedForHome(home, false)
	if err != nil {
		return err
	}
	return prepareVisionSource(ctx, managed, work, reg, cap, termsID, images, maxPages, maxUSD, retry, time.Now, nil)
}

func prepareVision(ctx context.Context, managed, work string, reg *registry.Registry, cap registry.OCRCap, termsID string, images [][]byte, maxPages int, maxUSD int64, retry bool, clock func() time.Time, client *Client) error {
	return prepareVisionSource(ctx, managed, work, reg, cap, termsID, memoryVisionPages(images), maxPages, maxUSD, retry, clock, client)
}

func prepareVisionSource(ctx context.Context, managed, work string, reg *registry.Registry, cap registry.OCRCap, termsID string, images visionPages, maxPages int, maxUSD int64, retry bool, clock func() time.Time, client *Client) (result error) {
	if reg == nil || clock == nil || termsID != googleTermsID {
		return errors.New("invalid vision preparation")
	}
	if _, err := prepareCheckerSelections(reg, cap); err != nil {
		return err
	}
	if err := validateVisionPages(ctx, images); err != nil {
		return err
	}
	terms, ok := reg.OCRProviderTerms[termsID]
	if !ok {
		return errors.New("missing vision terms")
	}
	termsBytes, err := json.Marshal(terms)
	if err != nil {
		return err
	}
	recipeID, err := visionPreparationRecipe(reg, cap, termsID)
	if err != nil {
		return err
	}
	recipe, recipeHash, err := encodeVisionRecipeID(recipeID)
	if err != nil {
		return err
	}
	key, err := (visionBundleKey{Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, Recipe: recipeHash, Terms: hashLine(termsBytes)}).digest()
	if err != nil {
		return err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	l, err := openLedgerWithContext(ctx, managed, work, clock)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, l.Close()) }()
	l.registry = reg
	if err = checkVisionPageIdentities(l, cap, termsID, hashLine(termsBytes), key, images); err != nil {
		return err
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	var parent string
	for _, kind := range []string{"vision", "check"} {
		path, parentErr := sequence.bundleParent(kind, key)
		if parentErr != nil {
			return parentErr
		}
		dir, openErr := releaseverify.OpenPrivateDirectory(path)
		if openErr != nil {
			return openErr
		}
		cleanErr := cleanBundleStages(dir, l.file, sequence.bundleDevice, path, bundleStageShape())
		closeErr := dir.Close()
		if cleanErr != nil || closeErr != nil {
			return errors.Join(cleanErr, closeErr)
		}
		if kind == "vision" {
			parent = path
		}
	}
	_, err = os.Lstat(filepath.Join(parent, key))
	replace := err == nil
	if replace {
		if err = reuseOrRepairVision(l, sequence, cap, termsID, hashLine(termsBytes), key, recipe, recipeHash, images, reg.OCRProviderTerms, true); err == nil {
			return prepareCheck(ctx, l, key, reg, cap, maxPages, maxUSD, retry, clock, client)
		}
		if recipeID != registry.CurrentVisionRecipe {
			return err
		}
		if !retry {
			return err
		}
		source, bundle, target, openErr := sequence.openRetirableBundle("vision", key)
		if openErr != nil {
			return openErr
		}
		if closeErr := errors.Join(source.Close(), bundle.Close(), target.Close()); closeErr != nil {
			return closeErr
		}
		if err = validateVisionRetry(l, cap, termsID, hashLine(termsBytes), key, images); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if recipeID != registry.CurrentVisionRecipe {
		if err = reuseOrRepairVision(l, sequence, cap, termsID, hashLine(termsBytes), key, recipe, recipeHash, images, reg.OCRProviderTerms, false); err != nil {
			return err
		}
		return prepareCheck(ctx, l, key, reg, cap, maxPages, maxUSD, retry, clock, client)
	}
	version, _ := registry.VisionRendererVersion(recipeID)
	if version != pdftext.Version {
		return errors.New("vision renderer version mismatch")
	}
	provider := func(ctx context.Context, image []byte) (string, error) {
		if client == nil {
			var clientErr error
			client, clientErr = NewClient(reg)
			if clientErr != nil {
				return "", clientErr
			}
		}
		return client.Recognize(ctx, image)
	}
	scoped := withDebitLimits(ctx, maxPages, maxUSD)
	texts, err := runVisionSource(scoped, l, cap, maxPages, termsID, hashLine(termsBytes), key, images, clock, provider, retry)
	if err != nil {
		return err
	}
	if err = publishVision(l, sequence, cap, termsID, hashLine(termsBytes), key, recipe, recipeHash, images, texts, reg.OCRProviderTerms, replace); err != nil {
		return err
	}
	return prepareCheck(ctx, l, key, reg, cap, maxPages, maxUSD, retry, clock, client)
}

func publishVision(l *ledger, sequence *ledgerSequence, cap registry.OCRCap, termsID, termsHash, key string, recipe []byte, recipeHash string, images visionPages, texts []string, terms map[string]registry.OCRTerms, replace bool) error {
	files, err := buildVisionFiles(l, cap, termsID, termsHash, recipe, recipeHash, images, texts, terms)
	if err != nil {
		return err
	}
	if err = publishVisionFilesSource(l, sequence, key, files, terms, replace, images); err != nil {
		return err
	}
	return verifyVisionBundle(l, key, terms)
}

func buildVisionFiles(l *ledger, cap registry.OCRCap, termsID, termsHash string, recipe []byte, recipeHash string, images visionPages, texts []string, terms map[string]registry.OCRTerms) (map[string][]byte, error) {
	if images.count() != len(texts) || images.count() == 0 {
		return nil, errors.New("incomplete vision pages")
	}
	rows := make([]bundlePage, images.count())
	refs := make([]fileReference, images.count())
	files := map[string][]byte{"recipe.json": recipe}
	for i := 0; i < images.count(); i++ {
		ref, readErr := images.reference(i)
		if readErr != nil {
			return nil, readErr
		}
		refs[i] = ref
		rows[i] = bundlePage{Page: i + 1, Text: texts[i], ImageSHA256: refs[i].SHA256}
	}
	pages, digest, err := encodeBundlePages(rows)
	if err != nil {
		return nil, err
	}
	files["pages.jsonl"] = pages
	key, err := (visionBundleKey{Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, Recipe: recipeHash, Terms: termsHash}).digest()
	if err != nil {
		return nil, err
	}
	attempts, err := l.attempts()
	if err != nil {
		return nil, err
	}
	ids := make(map[string]bool)
	for id, attempt := range attempts {
		if attempt.record.Kind == "vision" && attempt.record.Bundle == key && !attempt.superseded && attempt.state == stateSucceeded {
			ids[id] = true
		}
	}
	prefix, err := evidencePrefix(l, ids, "page")
	if err != nil {
		return nil, err
	}
	manifest := visionManifest{SchemaVersion: 1, Code: cap.Code, Version: cap.Version, PDFSHA256: cap.SourceSHA256, Recipe: fileReference{SHA256: recipeHash, Size: int64(len(recipe))}, TermsID: termsID, TermsSHA256: termsHash, Ledger: prefix, Pages: fileReference{SHA256: digest, Size: int64(len(pages))}, Images: refs}
	if err = proofVision(l, manifest, rows, terms); err != nil {
		return nil, fmt.Errorf("prove vision evidence: %w", err)
	}
	files["manifest.json"], _, err = encodeVisionManifest(manifest)
	if err != nil {
		return nil, err
	}
	return files, nil
}
