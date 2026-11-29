package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type checkNotPublishedError struct{}

func (checkNotPublishedError) Error() string { return "check not published" }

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
	if _, err = proofCheck(l, visionKey, keyDigest, reg.OCRProviderTerms); err == nil {
		return nil
	}
	_, err = prepareMissingCheck(ctx, l, visionKey, vision, reg, cap, key, maxPages, maxUSD, retry, clock, client)
	if err != nil {
		return err
	}
	return checkNotPublishedError{}
}
