package ocr

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

const correctedCheckRecipeID = "agent-sol/framework-ocr-check-corrected-1"

type correctedCheckInput struct {
	visionKey    string
	vision       bundleContents
	correction   ledgerRecord
	check        readingCheck
	termsStart   time.Time
	termsEnd     time.Time
	correctionAt time.Time
}

func correctedCheckEdition(reg *registry.Registry, code, version string) (*registry.Framework, error) {
	var edition *registry.Framework
	for i := range reg.Frameworks {
		f := &reg.Frameworks[i]
		if f.Code == code && f.Version == version {
			if edition != nil {
				return nil, errors.New("duplicate edition")
			}
			edition = f
		}
	}
	if edition == nil || edition.OCR == nil || edition.OCR.SchemaVersion != 3 || edition.OCR.Correction == nil || edition.OCR.Correction.Recipe != correctionRecipeID || edition.OCR.Correction.Terms != correctionTermsID {
		return nil, errors.New("invalid correction registry")
	}
	found := false
	for _, pair := range edition.OCR.Correction.Checkers {
		if pair.CheckerRecipe == correctedCheckRecipeID && pair.CheckerTerms == correctionTermsID {
			found = true
		}
	}
	if !found {
		return nil, errors.New("missing corrected checker")
	}
	return edition, nil
}

func correctedCheckInputs(ctx context.Context, l *ledger, reg *registry.Registry, code, version, manifest string, options AgentExportOptions) (correctedCheckInput, error) {
	var in correctedCheckInput
	if l == nil || reg == nil {
		return in, errors.New("missing corrected check state")
	}
	if _, err := correctedCheckEdition(reg, code, version); err != nil {
		return in, err
	}
	edition, visionKey, vision, err := editionVision(ctx, l, reg, code, version, options)
	if err != nil {
		return in, err
	}
	return correctedCheckInputFor(l, visionKey, vision, manifest, uint64(len(l.records)), edition.OCR.Checkers, reg.OCRProviderTerms)
}

func correctedCheckInputFor(l *ledger, visionKey string, vision bundleContents, manifest string, before uint64, checkers []registry.OCRChecker, terms map[string]registry.OCRTerms) (correctedCheckInput, error) {
	var in correctedCheckInput
	digest, ok := captureTerm(terms, correctionTermsID, "coding-agents")
	if !ok {
		return in, errors.New("invalid corrected check terms")
	}
	term := terms[correctionTermsID]
	start, err := time.Parse("2006-01-02", term.ApprovedOn)
	if err != nil {
		return in, err
	}
	end, err := time.Parse("2006-01-02", term.ReviewUntil)
	if err != nil {
		return in, err
	}
	record, err := correctionForManifest(l, hashLine(vision.Manifest), manifest, before)
	if err != nil {
		return in, err
	}
	bound, err := proofCorrection(l, record, visionKey, checkers, terms)
	if err != nil {
		return in, err
	}
	if bound.manifestSHA256 != manifest {
		return in, errors.New("corrected reading changed")
	}
	input, err := readingInputDigest(filepath.Join(l.work, "ocr", "vision", visionKey, "images"), vision.Vision.Images, bound.pages, nil)
	if err != nil {
		return in, err
	}
	at, err := utcTime(record.At)
	if err != nil {
		return in, err
	}
	_, recipe, err := encodeCorrectedCheckRecipe()
	if err != nil {
		return in, err
	}
	v := vision.Vision
	reading := checkerReading{operation: "corrected_check", code: v.Code, version: v.Version, pdf: v.PDFSHA256, manifest: manifest, input: input, visionKey: visionKey, images: v.Images, pages: bound.pages}
	check := readingCheck{reading: reading, recipeDigest: recipe, termsID: correctionTermsID, terms: digest}
	return correctedCheckInput{visionKey: visionKey, vision: vision, correction: record, check: check, termsStart: start, termsEnd: end.AddDate(0, 0, 1), correctionAt: at}, nil
}

func correctionForManifest(l *ledger, visionDigest, manifest string, before uint64) (ledgerRecord, error) {
	if !validHex(manifest, 64) || before > uint64(len(l.records)) {
		return ledgerRecord{}, errors.New("invalid corrected reading")
	}
	var found *ledgerRecord
	for i := range l.records[:before] {
		r := l.records[i]
		if r.Kind != "ocr_correction" || r.VisionManifestSHA256 != visionDigest {
			continue
		}
		path, err := agentBundlePath(l, r)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return ledgerRecord{}, err
		}
		dir, err := releaseverify.OpenPrivateDirectory(path)
		if err != nil {
			return ledgerRecord{}, err
		}
		data, readErr := readPrivateAt(dir, "manifest.json", 1024*1024)
		identityErr := verifyDirectoryIdentity(path, dir)
		if err = errors.Join(readErr, identityErr, dir.Close()); err != nil {
			return ledgerRecord{}, err
		}
		if hashLine(data) != manifest {
			continue
		}
		if found != nil {
			return ledgerRecord{}, errors.New("duplicate corrected reading")
		}
		found = &l.records[i]
	}
	if found == nil {
		return ledgerRecord{}, errors.New("corrected reading not found")
	}
	return *found, nil
}

func readingInputDigest(imagesPath string, images []fileReference, pages []bundlePage, sealed *sealedFileReader) (string, error) {
	if len(pages) == 0 || len(pages) != len(images) || len(pages) > maxPages {
		return "", errors.New("invalid reading pages")
	}
	dir, err := releaseverify.OpenPrivateDirectory(imagesPath)
	if err != nil {
		return "", err
	}
	defer func() { _ = dir.Close() }()
	hasher := newBundleInputHasher(len(pages))
	for i, ref := range images {
		if pages[i].Page != i+1 || pages[i].ImageSHA256 != ref.SHA256 {
			return "", errors.New("invalid reading page")
		}
		if err = verifySourceMember(sealed, dir, imagesPath, strconv.Itoa(i+1)+".jpg", ref, maxPageBytes, func(r io.Reader) error { return hasher.writeImage(ref.Size, r) }); err != nil {
			return "", err
		}
		hasher.writeText(pages[i].Text)
	}
	return hasher.digest(), verifyDirectoryIdentity(imagesPath, dir)
}
