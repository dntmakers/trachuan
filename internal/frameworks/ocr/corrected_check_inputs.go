package ocr

import (
	"bytes"
	"context"
	"errors"
	"io"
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
	depth        int
	links        []chainLink
}

func correctedCheckEdition(reg *registry.Registry, code, version string) (*registry.Framework, error) {
	edition, err := correctionEdition(reg, code, version)
	if err != nil {
		return nil, err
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
	return correctedCheckInputFor(l, visionKey, vision, manifest, uint64(len(l.records)), edition.OCR, reg.OCRProviderTerms)
}

func correctedCheckInputFor(l *ledger, visionKey string, vision bundleContents, manifest string, before uint64, ocr *registry.OCR, terms map[string]registry.OCRTerms) (correctedCheckInput, error) {
	verified, err := readVerifiedVisionBundle(l, visionKey, terms)
	if err != nil {
		return correctedCheckInput{}, err
	}
	if !bytes.Equal(verified.Manifest, vision.Manifest) || verified.InputSHA256 != vision.InputSHA256 {
		return correctedCheckInput{}, errors.New("vision bundle changed")
	}
	return correctedCheckInputWithin(l, visionKey, verified, manifest, before, ocr, terms, maxCorrectionDepth)
}

func correctedCheckInputWithin(l *ledger, visionKey string, vision bundleContents, manifest string, before uint64, ocr *registry.OCR, terms map[string]registry.OCRTerms, limit int) (correctedCheckInput, error) {
	if l == nil || ocr == nil {
		return correctedCheckInput{}, errors.New("invalid corrected reading")
	}
	return liveChain(l, visionKey, vision, ocr, terms).correctedCheckInput(manifest, before, limit)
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
		digest, ok, err := agentManifestDigest(l, r)
		if err != nil {
			return ledgerRecord{}, err
		}
		if !ok || digest != manifest {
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
