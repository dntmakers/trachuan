package ocr

import (
	"errors"
	"fmt"
	"slices"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type chainLink struct {
	digest string
	record ledgerRecord
	check  *checkManifest
}

type chainSource interface {
	view() *ledger
	imagesPath(c *correctionChain) (string, *sealedFileReader, error)
	visionSource(c *correctionChain, digest string) (*boundCheck, checkManifest, error)
	correctedSource(c *correctionChain, digest string) (ledgerRecord, bundleContents, agentCheckMembers, error)
	correction(c *correctionChain, manifest string, before uint64) (ledgerRecord, correctedBundle, error)
}

type correctionChain struct {
	source    chainSource
	visionKey string
	vision    bundleContents
	ocr       *registry.OCR
	terms     map[string]registry.OCRTerms
}

func (c *correctionChain) base(sourceDigest string, limit int) (correctionBase, error) {
	if c.ocr == nil || limit < 0 {
		return correctionBase{}, errors.New("invalid correction base")
	}
	bound, source, err := c.source.visionSource(c, sourceDigest)
	if err == nil {
		if err = eligibleCorrectionSource(bound); err != nil {
			return correctionBase{}, err
		}
		at, sequence, e := latestProofRecord(c.source.view(), c.visionKey, c.vision.Vision.Ledger, source)
		if e != nil {
			return correctionBase{}, e
		}
		link := chainLink{digest: sourceDigest, check: &source}
		return correctionBase{source: bound, links: []chainLink{link}, pages: c.vision.Pages, inputSHA256: c.vision.InputSHA256, inputAt: at, proofSequence: sequence}, nil
	}
	if !errors.Is(err, errSourceCheckNotFound) {
		return correctionBase{}, err
	}
	record, bundle, members, err := c.source.correctedSource(c, sourceDigest)
	if err != nil {
		return correctionBase{}, err
	}
	if limit < 1 {
		return correctionBase{}, fmt.Errorf("correction chain exceeds %d corrections", maxCorrectionDepth)
	}
	in, err := c.correctedCheckInput(record.CorrectedManifestSHA256, record.Sequence, limit)
	if err != nil {
		return correctionBase{}, fmt.Errorf("verify corrected source check: %w", err)
	}
	check, err := c.proveCorrectedCheck(record, bundle, members, in)
	if err != nil {
		return correctionBase{}, fmt.Errorf("verify corrected source check: %w", err)
	}
	if check.binding.CheckManifestSHA256 != sourceDigest {
		return correctionBase{}, errors.New("source check changed")
	}
	if err = eligibleCorrectionSource(check); err != nil {
		return correctionBase{}, err
	}
	at, err := utcTime(record.At)
	if err != nil {
		return correctionBase{}, err
	}
	links := append(slices.Clone(in.links), chainLink{digest: sourceDigest, record: record, check: &bundle.Check})
	return correctionBase{source: check, links: links, pages: in.check.reading.pages, inputSHA256: in.check.reading.input, depth: in.depth, inputAt: at, proofSequence: record.Sequence}, nil
}

func (c *correctionChain) correctionInput(sourceDigest string, limit int) (correctionInput, error) {
	digest, start, end, err := correctionTermsWindow(c.terms)
	if err != nil {
		return correctionInput{}, err
	}
	base, err := c.base(sourceDigest, limit)
	if err != nil {
		return correctionInput{}, err
	}
	return correctionInput{visionKey: c.visionKey, vision: c.vision, sourceDigest: sourceDigest, findings: base.source.result.Findings, termsDigest: digest, termsStart: start, termsEnd: end, inputAt: base.inputAt, proofSequence: base.proofSequence, pages: base.pages, inputSHA256: base.inputSHA256, depth: base.depth, links: base.links}, nil
}

func (c *correctionChain) proveCorrection(record ledgerRecord, bundle correctedBundle, limit int) (*boundCorrection, error) {
	if record.Kind != "ocr_correction" || limit < 1 {
		return nil, errors.New("invalid correction proof")
	}
	in, err := c.correctionInput(record.SourceCheckManifestSHA256, limit-1)
	if err != nil {
		return nil, err
	}
	return verifyCorrectionBundle(c.source.view().id, record, in, bundle)
}

func (c *correctionChain) correctedCheckInput(manifest string, before uint64, limit int) (correctedCheckInput, error) {
	record, bundle, err := c.source.correction(c, manifest, before)
	if err != nil {
		return correctedCheckInput{}, err
	}
	bound, err := c.proveCorrection(record, bundle, limit)
	if err != nil {
		return correctedCheckInput{}, err
	}
	if bound.manifestSHA256 != manifest {
		return correctedCheckInput{}, errors.New("corrected reading changed")
	}
	return c.readingInput(record, bound)
}

func (c *correctionChain) readingInput(record ledgerRecord, bound *boundCorrection) (correctedCheckInput, error) {
	digest, start, end, err := correctionTermsWindow(c.terms)
	if err != nil {
		return correctedCheckInput{}, fmt.Errorf("invalid corrected check terms: %w", err)
	}
	images, sealed, err := c.source.imagesPath(c)
	if err != nil {
		return correctedCheckInput{}, err
	}
	input, err := readingInputDigest(images, c.vision.Vision.Images, bound.pages, sealed)
	if err != nil {
		return correctedCheckInput{}, err
	}
	at, err := utcTime(record.At)
	if err != nil {
		return correctedCheckInput{}, err
	}
	_, recipe, err := encodeCorrectedCheckRecipe()
	if err != nil {
		return correctedCheckInput{}, err
	}
	v := c.vision.Vision
	reading := checkerReading{operation: "corrected_check", code: v.Code, version: v.Version, pdf: v.PDFSHA256, manifest: bound.manifestSHA256, input: input, visionKey: c.visionKey, images: v.Images, pages: bound.pages}
	check := readingCheck{reading: reading, recipeDigest: recipe, termsID: correctionTermsID, terms: digest}
	return correctedCheckInput{visionKey: c.visionKey, vision: c.vision, correction: record, check: check, termsStart: start, termsEnd: end, correctionAt: at, depth: bound.depth, links: bound.links}, nil
}

func (c *correctionChain) proveCorrectedCheck(record ledgerRecord, bundle bundleContents, members agentCheckMembers, in correctedCheckInput) (*boundCheck, error) {
	if c.ocr.Correction == nil || record.Kind != "agent_check" || !correctedCheckerPaired(c.ocr.Correction.Checkers, record, c.terms) {
		return nil, errors.New("corrected check record mismatch")
	}
	for _, r := range c.source.view().records {
		if r.Kind == "agent_check" && r.CheckKey == record.CheckKey && r.Sequence != record.Sequence {
			return nil, errors.New("duplicate corrected check completion")
		}
	}
	return verifyCorrectedCheckBundle(c.source.view().id, record, in, bundle, members)
}
