package ocr

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

func reuseOrRepairVision(l *ledger, sequence *ledgerSequence, cap registry.OCRCap, termsID, termsHash, key string, recipe []byte, recipeHash string, images [][]byte, terms map[string]registry.OCRTerms) error {
	if verifyVisionBundle(l, key, terms) == nil {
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
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return err
	}
	if err = sequence.retireBundle("vision", key, hex.EncodeToString(id[:])); err != nil {
		return err
	}
	if err = sequence.publishBundle("vision", key, files); err != nil {
		return err
	}
	return verifyVisionBundle(l, key, terms)
}

func visionImagesEqual(work, key string, images [][]byte) (bool, error) {
	bundle, err := readBundle(work, "vision", key)
	if err != nil {
		return false, err
	}
	if len(images) != len(bundle.Vision.Images) {
		return false, nil
	}
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Join(work, "ocr", "vision", key, "images"))
	if err != nil {
		return false, err
	}
	defer func() { _ = dir.Close() }()
	for i, ref := range bundle.Vision.Images {
		match := false
		err = verifyBundleMember(dir, strconv.Itoa(i+1)+".jpg", ref, maxPageBytes, func(r io.Reader) error {
			data, readErr := io.ReadAll(r)
			if readErr == nil {
				match = bytes.Equal(data, images[i])
			}
			return readErr
		})
		if err != nil {
			return false, err
		}
		if !match {
			return false, nil
		}
	}
	return true, nil
}

func paidVisionReadings(l *ledger, key string, images [][]byte) ([]string, error) {
	if len(images) == 0 || len(images) > maxPages {
		return nil, errors.New("invalid current render")
	}
	attempts, err := l.attempts()
	if err != nil {
		return nil, err
	}
	texts := make([]string, len(images))
	seen := make([]bool, len(images))
	for _, attempt := range attempts {
		record := attempt.record
		if record.Kind != "vision" || record.Bundle != key || attempt.superseded || attempt.state != stateSucceeded {
			continue
		}
		if record.Page < 1 || record.Page > len(images) || seen[record.Page-1] {
			return nil, errors.New("invalid paid vision page")
		}
		index := record.Page - 1
		if hashLine(images[index]) != record.Image {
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
