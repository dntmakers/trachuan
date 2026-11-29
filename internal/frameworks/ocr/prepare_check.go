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
	term, ok := reg.OCRProviderTerms[claudeTermsID]
	if !ok {
		return errors.New("missing checker terms")
	}
	termBytes, err := json.Marshal(term)
	if err != nil {
		return err
	}
	_, recipeHash, err := encodeCheckerRecipe()
	if err != nil {
		return err
	}
	key := checkerKey{VisionManifest: hashLine(vision.Manifest), Recipe: recipeHash, Terms: hashLine(termBytes)}
	keyDigest, err := key.digest()
	if err != nil {
		return err
	}
	if bound, proofErr := proofCheck(l, visionKey, keyDigest, reg.OCRProviderTerms); proofErr == nil {
		return publishReviewQueue(l, bound)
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
