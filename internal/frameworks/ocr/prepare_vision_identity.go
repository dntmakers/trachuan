package ocr

import (
	"context"
	"errors"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func visionPreparationRecipe(reg *registry.Registry, cap registry.OCRCap, termsID string) (string, error) {
	approved, err := reg.OCRCapFor(cap.Code, cap.Version, cap.SourceSHA256)
	if err != nil || approved != cap {
		return "", errors.New("invalid vision approval identity")
	}
	id := ""
	matches := 0
	for _, edition := range reg.Frameworks {
		if edition.Code != cap.Code || edition.Version != cap.Version {
			continue
		}
		matches++
		if edition.OCR == nil || edition.OCR.VisionTerms != termsID || edition.Parser != "" && edition.ParseSource != edition.OCR.Source {
			return "", errors.New("invalid vision registry identity")
		}
		files := 0
		for _, file := range edition.Files {
			if file.Path == edition.OCR.Source && file.Format == "pdf" && (file.Role == "text" || file.Role == "guide" && edition.Parser == "") && file.SHA256 == cap.SourceSHA256 {
				files++
			}
		}
		if files != 1 {
			return "", errors.New("invalid vision source identity")
		}
		id = edition.OCR.VisionRecipe
	}
	if _, ok := registry.VisionRendererVersion(id); matches != 1 || !ok {
		return "", errors.New("invalid vision recipe identity")
	}
	return id, nil
}

func validateVisionPages(ctx context.Context, images visionPages) error {
	if images == nil || images.count() < 1 || images.count() > maxPages {
		return errors.New("invalid current render")
	}
	for i := 0; i < images.count(); i++ {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		ref, err := images.reference(i)
		if err != nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		data, release, err := images.read(i)
		if err != nil {
			return err
		}
		valid := len(data) > 0 && len(data) <= maxPageBytes && ref.Size == int64(len(data)) && ref.SHA256 == hashLine(data)
		release()
		if !valid {
			return errors.New("invalid rendered page")
		}
	}
	return nil
}

func checkVisionPageIdentities(l *ledger, cap registry.OCRCap, termsID, termsHash, key string, images visionPages) error {
	if images == nil || images.count() < 1 || images.count() > maxPages {
		return errors.New("invalid current render")
	}
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	for _, attempt := range attempts {
		r := attempt.record
		if r.Kind != "vision" || r.Bundle != key {
			continue
		}
		if r.Page < 1 || r.Page > images.count() || r.Code != cap.Code || r.Version != cap.Version || r.PDF != cap.SourceSHA256 || r.TermsID != termsID || r.TermsDigest != termsHash {
			return errors.New("current render differs from paid image")
		}
		ref, readErr := images.reference(r.Page - 1)
		if readErr != nil {
			return readErr
		}
		if r.Image != ref.SHA256 {
			return errors.New("current render differs from paid image")
		}
	}
	return nil
}
