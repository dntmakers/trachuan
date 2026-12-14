package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func ActivateOpenAIEdition(ctx context.Context, work string, reg *registry.Registry, code, version, key string) (result OpenAIActivationResult, resultErr error) {
	home, err := accountHome()
	if err != nil {
		return result, err
	}
	managed, err := managedForHome(home, false)
	if err != nil {
		return result, err
	}
	l, err := openLedgerState(ctx, managed, work, time.Now, true)
	if err != nil {
		return result, err
	}
	defer func() { resultErr = errors.Join(resultErr, l.Close()) }()
	client, err := NewClient(reg)
	if err != nil {
		return result, err
	}
	return activateOpenAIEdition(ctx, l, reg, code, version, key, client)
}

func activateOpenAIEdition(ctx context.Context, l *ledger, reg *registry.Registry, code, version, key string, client *Client) (OpenAIActivationResult, error) {
	invalid := func() (OpenAIActivationResult, error) {
		return OpenAIActivationResult{}, errors.New("invalid OCR activation edition")
	}
	if reg == nil || l == nil || client == nil {
		return invalid()
	}
	var selected *registry.Framework
	for i := range reg.Frameworks {
		f := &reg.Frameworks[i]
		if f.Code == code && f.Version == version {
			if selected != nil {
				return invalid()
			}
			selected = f
		}
	}
	if selected == nil || selected.OCR == nil || selected.OCR.VisionTerms != googleTermsID {
		return invalid()
	}
	var pdf string
	for _, f := range selected.Files {
		if f.Path == selected.OCR.Source {
			if pdf != "" {
				return invalid()
			}
			pdf = f.SHA256
		}
	}
	if !validHex(pdf, 64) {
		return invalid()
	}
	terms, ok := reg.OCRProviderTerms[googleTermsID]
	if !ok {
		return invalid()
	}
	encoded, err := json.Marshal(terms)
	if err != nil {
		return invalid()
	}
	_, recipe, err := encodeVisionRecipeID(selected.OCR.VisionRecipe)
	if err != nil {
		return invalid()
	}
	visionKey, err := (visionBundleKey{Code: code, Version: version, PDF: pdf, Recipe: recipe, Terms: hashLine(encoded)}).digest()
	if err != nil {
		return invalid()
	}
	vision, err := readVerifiedVisionBundle(l, visionKey, reg.OCRProviderTerms)
	if err != nil {
		return invalid()
	}
	return client.activateOpenAI(ctx, l, len(vision.Pages), key)
}
