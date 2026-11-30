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
)

func prepareCheck(ctx context.Context, l *ledger, visionKey string, reg *registry.Registry, cap registry.OCRCap, maxPages int, maxUSD int64, retry bool, clock func() time.Time, client *Client) error {
	vision, err := readBundle(l.work, "vision", visionKey)
	if err != nil {
		return err
	}
	selections, err := prepareCheckerSelections(reg, cap)
	if err != nil {
		return err
	}
	if len(selections) < 1 || len(selections) > 3 {
		return errors.New("invalid checker selection")
	}
	candidates, err := checkerCandidates(selections, hashLine(vision.Manifest), reg.OCRProviderTerms)
	if err != nil {
		return err
	}
	_, _, bound, err := selectLiveChecker(l, visionKey, candidates, reg.OCRProviderTerms)
	if err != nil {
		return err
	}
	if bound != nil {
		return publishReviewQueue(l, bound)
	}
	checkers, err := prepareCheckerKeys(reg, cap, hashLine(vision.Manifest))
	if err != nil {
		return err
	}
	if reconcileErr := l.reconcilePublishedEvidence(clock()); reconcileErr != nil {
		return reconcileErr
	}
	for _, key := range checkers {
		_, successErr := successfulCheckAttempt(l, cap, key)
		if successErr == nil {
			return prepareCheckKey(ctx, l, visionKey, vision, reg, cap, key, maxPages, maxUSD, retry, clock, client)
		}
		if !errors.Is(successErr, errCheckerSuccessMissing) {
			return successErr
		}
	}
	for _, key := range checkers {
		err = prepareCheckKey(ctx, l, visionKey, vision, reg, cap, key, maxPages, maxUSD, retry, clock, client)
		if err == nil {
			return nil
		}
		if !errors.Is(err, errClaudeBillingRefusal) && !errors.Is(err, errOpenAIBillingRefusal) {
			return err
		}
	}
	return errors.New("all checker providers refused billing")
}

func prepareCheckKey(ctx context.Context, l *ledger, visionKey string, vision bundleContents, reg *registry.Registry, cap registry.OCRCap, key checkerKey, maxPages int, maxUSD int64, retry bool, clock func() time.Time, client *Client) error {
	keyDigest, err := key.digest()
	if err != nil {
		return err
	}
	path := filepath.Join(l.work, "ocr", "check", keyDigest)
	_, statErr := os.Lstat(path)
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	var id string
	if statErr == nil {
		id, err = successfulCheckAttempt(l, cap, key)
	}
	if statErr != nil || (err != nil && retry) {
		if statErr == nil {
			sequence, sequenceErr := l.beginWriteSequence()
			if sequenceErr != nil {
				return sequenceErr
			}
			source, bundle, target, openErr := sequence.openRetirableBundle("check", keyDigest)
			if openErr != nil {
				return openErr
			}
			if closeErr := errors.Join(source.Close(), bundle.Close(), target.Close()); closeErr != nil {
				return closeErr
			}
		}
		id, err = prepareMissingCheck(ctx, l, visionKey, vision, reg, cap, key, maxPages, maxUSD, retry, clock, client)
	}
	if err != nil {
		return fmt.Errorf("prepare checker evidence: %w", err)
	}
	files, err := buildCheckFiles(l, vision, cap, key, id)
	if err != nil {
		return fmt.Errorf("prove checker evidence: %w", err)
	}
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	if err = publishCheckFiles(l, sequence, visionKey, keyDigest, files, reg.OCRProviderTerms, statErr == nil); err != nil {
		return err
	}
	bound, err := proofCheck(l, visionKey, keyDigest, reg.OCRProviderTerms)
	if err != nil {
		return err
	}
	return publishReviewQueue(l, bound)
}

func prepareCheckerKeys(reg *registry.Registry, cap registry.OCRCap, vision string) ([]checkerKey, error) {
	selection, err := prepareCheckerSelections(reg, cap)
	if err != nil {
		return nil, err
	}
	if len(selection) < 1 || len(selection) > 3 {
		return nil, errors.New("invalid checker selection")
	}
	keys := make([]checkerKey, 0, len(selection))
	seen := make(map[string]bool)
	for _, selected := range selection {
		if selected.CheckerRecipe == agentRecipeID {
			continue
		}
		if seen[selected.CheckerTerms] {
			return nil, errors.New("duplicate checker provider")
		}
		seen[selected.CheckerTerms] = true
		term, ok := reg.OCRProviderTerms[selected.CheckerTerms]
		if !ok {
			return nil, errors.New("missing checker terms")
		}
		termBytes, err := json.Marshal(term)
		if err != nil {
			return nil, err
		}
		var recipe string
		switch selected.CheckerRecipe {
		case "claude-opus-5-5/high/framework-ocr-check-1":
			if selected.CheckerTerms != claudeTermsID {
				return nil, errors.New("invalid checker terms")
			}
			_, recipe, err = encodeCheckerRecipe()
		case "gpt-6-astra/high/framework-ocr-check-2":
			if selected.CheckerTerms != openAITermsID {
				return nil, errors.New("invalid checker terms")
			}
			_, recipe, err = encodeOpenAICheckerRecipe()
		default:
			return nil, errors.New("invalid checker recipe")
		}
		if err != nil {
			return nil, err
		}
		keys = append(keys, checkerKey{VisionManifest: vision, Recipe: recipe, Terms: hashLine(termBytes)})
	}
	if len(keys) == 0 {
		return nil, errors.New("agent checker evidence missing; run agent-export and agent-import")
	}
	return keys, nil
}

func prepareCheckerSelections(reg *registry.Registry, cap registry.OCRCap) ([]registry.OCRChecker, error) {
	for _, edition := range reg.Frameworks {
		if edition.Code != cap.Code || edition.Version != cap.Version || edition.OCR == nil {
			continue
		}
		return registryCheckers(edition.OCR)
	}
	return []registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}}, nil
}
