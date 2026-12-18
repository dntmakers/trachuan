package ocr

import (
	"encoding/json"
	"errors"
)

type agentBatchPage struct {
	PhysicalPage int           `json:"physical_page"`
	Image        fileReference `json:"image"`
	Text         fileReference `json:"text"`
}
type agentBatch struct {
	Batch int              `json:"batch"`
	Pages []agentBatchPage `json:"pages"`
}
type agentBatches struct {
	SchemaVersion           int          `json:"schema_version"`
	RunID                   string       `json:"run_id"`
	Code                    string       `json:"code"`
	Version                 string       `json:"version"`
	PDFSHA256               string       `json:"pdf_sha256"`
	VisionManifestSHA256    string       `json:"vision_manifest_sha256,omitempty"`
	CorrectedManifestSHA256 string       `json:"corrected_manifest_sha256,omitempty"`
	InputSHA256             string       `json:"input_sha256"`
	RecipeSHA256            string       `json:"recipe_sha256"`
	TermsID                 string       `json:"terms_id"`
	TermsSHA256             string       `json:"terms_sha256"`
	Batches                 []agentBatch `json:"batches"`
}

type checkerReading struct {
	operation string
	code      string
	version   string
	pdf       string
	manifest  string
	input     string
	visionKey string
	images    []fileReference
	pages     []bundlePage
}

func visionCheckerReading(visionKey string, bundle bundleContents) checkerReading {
	return checkerReading{operation: "vision_check", code: bundle.Vision.Code, version: bundle.Vision.Version, pdf: bundle.Vision.PDFSHA256, manifest: hashLine(bundle.Manifest), input: bundle.InputSHA256, visionKey: visionKey, images: bundle.Vision.Images, pages: bundle.Pages}
}

func (r checkerReading) checkPages() []Page {
	pages := make([]Page, len(r.pages))
	for i, page := range r.pages {
		pages[i] = Page{Text: page.Text}
	}
	return pages
}

func encodeAgentBatches(runID string, bundle bundleContents, recipe, termsID, termsDigest string) ([]byte, int, error) {
	return encodeReadingBatches(runID, visionCheckerReading("", bundle), recipe, termsID, termsDigest)
}

func encodeReadingBatches(runID string, reading checkerReading, recipe, termsID, termsDigest string) ([]byte, int, error) {
	if !validHex(runID, 32) || len(reading.pages) == 0 || len(reading.pages) != len(reading.images) || len(reading.pages) > maxPages || !validHex(recipe, 64) || !validHex(termsDigest, 64) || !validHex(reading.input, 64) || !validHex(reading.pdf, 64) || !validHex(reading.manifest, 64) || reading.code == "" || reading.version == "" || termsID == "" {
		return nil, 0, errors.New("invalid agent batch input")
	}
	result := agentBatches{RunID: runID, Code: reading.code, Version: reading.version, PDFSHA256: reading.pdf, InputSHA256: reading.input, RecipeSHA256: recipe, TermsID: termsID, TermsSHA256: termsDigest}
	switch reading.operation {
	case "vision_check":
		result.SchemaVersion, result.VisionManifestSHA256 = 1, reading.manifest
	case "corrected_check":
		result.SchemaVersion, result.CorrectedManifestSHA256 = 2, reading.manifest
	default:
		return nil, 0, errors.New("invalid agent batch operation")
	}
	for i, page := range reading.pages {
		if page.Page != i+1 {
			return nil, 0, errors.New("invalid agent page order")
		}
		if i%8 == 0 {
			result.Batches = append(result.Batches, agentBatch{Batch: i/8 + 1, Pages: []agentBatchPage{}})
		}
		n := len(result.Batches) - 1
		result.Batches[n].Pages = append(result.Batches[n].Pages, agentBatchPage{PhysicalPage: i + 1, Image: reading.images[i], Text: fileReference{SHA256: hashLine([]byte(page.Text)), Size: int64(len(page.Text))}})
	}
	data, err := json.Marshal(result)
	if err != nil {
		return nil, 0, err
	}
	if len(data) > maxBundleBatchesBytes {
		return nil, 0, errors.New("agent batches exceed size limit")
	}
	return data, len(result.Batches), nil
}

func agentBatchesOperation(b agentBatches) (string, string, error) {
	switch {
	case b.SchemaVersion == 1 && validHex(b.VisionManifestSHA256, 64) && b.CorrectedManifestSHA256 == "":
		return "vision_check", b.VisionManifestSHA256, nil
	case b.SchemaVersion == 2 && validHex(b.CorrectedManifestSHA256, 64) && b.VisionManifestSHA256 == "":
		return "corrected_check", b.CorrectedManifestSHA256, nil
	}
	return "", "", errors.New("invalid agent batches operation")
}
