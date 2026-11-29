package ocr

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func publishVisionFiles(l *ledger, sequence *ledgerSequence, key string, files map[string][]byte, terms map[string]registry.OCRTerms, replace bool) error {
	return publishVisionFilesSource(l, sequence, key, files, terms, replace, nil)
}

func publishVisionFilesSource(l *ledger, sequence *ledgerSequence, key string, files map[string][]byte, terms map[string]registry.OCRTerms, replace bool, images visionPages) error {
	return sequence.publishBundleWithStage("vision", key, files, func(stage string, held *os.File) error {
		bundle, err := readBundleDirectory(stage, "vision")
		if err != nil {
			return err
		}
		manifest := bundle.Vision
		actual, err := (visionBundleKey{Code: manifest.Code, Version: manifest.Version, PDF: manifest.PDFSHA256, Recipe: manifest.Recipe.SHA256, Terms: manifest.TermsSHA256}).digest()
		if err != nil || actual != key {
			return errors.New("vision publication key mismatch")
		}
		if err = proofVision(l, bundle.Vision, bundle.Pages, terms); err != nil {
			return err
		}
		if err = verifyDirectoryIdentity(stage, held); err != nil {
			return err
		}
		if replace {
			var id [16]byte
			if _, err = rand.Read(id[:]); err != nil {
				return err
			}
			return sequence.retireBundle("vision", key, hex.EncodeToString(id[:]))
		}
		return nil
	}, images)
}

func validateVisionRetry(l *ledger, cap registry.OCRCap, termsID, termsHash, key string, images visionPages) error {
	if images.count() == 0 || images.count() > maxPages {
		return errors.New("invalid current render")
	}
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	damaged := false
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
		if attempt.superseded || attempt.state == stateDamaged {
			damaged = true
		}
	}
	if !damaged {
		return errors.New("no damaged Vision evidence")
	}
	return nil
}
