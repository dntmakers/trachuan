package ocr

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func reuseOrRepairVision(l *ledger, sequence *ledgerSequence, cap registry.OCRCap, termsID, termsHash, key string, recipe []byte, recipeHash string, images visionPages, terms map[string]registry.OCRTerms, replace bool) error {
	if replace && verifyVisionBundle(l, key, terms) == nil {
		same, err := visionImagesEqual(l.work, key, images)
		if err != nil {
			return err
		}
		if same {
			return nil
		}
	}
	texts, err := paidVisionReadings(l, key, images)
	if err != nil {
		return fmt.Errorf("cannot repair vision bundle: %w", err)
	}
	files, err := buildVisionFiles(l, cap, termsID, termsHash, recipe, recipeHash, images, texts, terms)
	if err != nil {
		return fmt.Errorf("cannot repair vision bundle: %w", err)
	}
	if err = publishVisionFilesSource(l, sequence, key, files, terms, replace, images); err != nil {
		return err
	}
	return verifyVisionBundle(l, key, terms)
}

var errRenderedVisionRead = errors.New("read rendered vision page")

func visionImagesEqual(work, key string, images visionPages) (bool, error) {
	bundle, err := readBundle(work, "vision", key)
	if err != nil {
		return false, err
	}
	if images.count() != len(bundle.Vision.Images) {
		return false, nil
	}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "ocr", "vision", key, "images"))
	if err != nil {
		return false, err
	}
	defer func() { _ = dir.Close() }()
	for i, ref := range bundle.Vision.Images {
		image, release, readErr := images.read(i)
		if readErr != nil {
			return false, fmt.Errorf("%w: %w", errRenderedVisionRead, readErr)
		}
		match := false
		err = verifyBundleMember(dir, strconv.Itoa(i+1)+".jpg", ref, maxPageBytes, func(r io.Reader) error {
			data, readErr := io.ReadAll(r)
			if readErr == nil {
				match = bytes.Equal(data, image)
			}
			return readErr
		})
		image = nil
		release()
		if err != nil {
			return false, err
		}
		if !match {
			return false, nil
		}
	}
	return true, nil
}

func paidVisionReadings(l *ledger, key string, images visionPages) ([]string, error) {
	if images.count() == 0 || images.count() > maxPages {
		return nil, errors.New("invalid current render")
	}
	attempts, err := l.attempts()
	if err != nil {
		return nil, err
	}
	texts := make([]string, images.count())
	seen := make([]bool, images.count())
	for _, attempt := range attempts {
		record := attempt.record
		if record.Kind != "vision" || record.Bundle != key || attempt.superseded || attempt.state != stateSucceeded {
			continue
		}
		if record.Page < 1 || record.Page > images.count() || seen[record.Page-1] {
			return nil, errors.New("invalid paid vision page")
		}
		index := record.Page - 1
		ref, readErr := images.reference(index)
		if readErr != nil {
			return nil, readErr
		}
		if ref.SHA256 != record.Image {
			return nil, errors.New("current render differs from paid image")
		}
		text, readErr := readPage(l.work, attempt.reading, record)
		if readErr != nil {
			return nil, readErr
		}
		seen[index], texts[index] = true, text
	}
	for _, ok := range seen {
		if !ok {
			return nil, errors.New("missing paid vision evidence")
		}
	}
	return texts, nil
}
