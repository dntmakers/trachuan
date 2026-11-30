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
	SchemaVersion        int          `json:"schema_version"`
	RunID                string       `json:"run_id"`
	Code                 string       `json:"code"`
	Version              string       `json:"version"`
	PDFSHA256            string       `json:"pdf_sha256"`
	VisionManifestSHA256 string       `json:"vision_manifest_sha256"`
	InputSHA256          string       `json:"input_sha256"`
	RecipeSHA256         string       `json:"recipe_sha256"`
	TermsID              string       `json:"terms_id"`
	TermsSHA256          string       `json:"terms_sha256"`
	Batches              []agentBatch `json:"batches"`
}

func encodeAgentBatches(runID string, bundle bundleContents, recipe, termsID, termsDigest string) ([]byte, int, error) {
	if !validHex(runID, 32) || len(bundle.Pages) == 0 || len(bundle.Pages) != len(bundle.Vision.Images) || len(bundle.Pages) > maxPages || !validHex(recipe, 64) || !validHex(termsDigest, 64) || !validHex(bundle.InputSHA256, 64) || !validHex(bundle.Vision.PDFSHA256, 64) || bundle.Vision.Code == "" || bundle.Vision.Version == "" || termsID == "" {
		return nil, 0, errors.New("invalid agent batch input")
	}
	result := agentBatches{SchemaVersion: 1, RunID: runID, Code: bundle.Vision.Code, Version: bundle.Vision.Version, PDFSHA256: bundle.Vision.PDFSHA256, VisionManifestSHA256: hashLine(bundle.Manifest), InputSHA256: bundle.InputSHA256, RecipeSHA256: recipe, TermsID: termsID, TermsSHA256: termsDigest}
	for i, page := range bundle.Pages {
		if page.Page != i+1 {
			return nil, 0, errors.New("invalid agent page order")
		}
		if i%8 == 0 {
			result.Batches = append(result.Batches, agentBatch{Batch: i/8 + 1, Pages: []agentBatchPage{}})
		}
		n := len(result.Batches) - 1
		result.Batches[n].Pages = append(result.Batches[n].Pages, agentBatchPage{PhysicalPage: i + 1, Image: bundle.Vision.Images[i], Text: fileReference{SHA256: hashLine([]byte(page.Text)), Size: int64(len(page.Text))}})
	}
	data, err := json.Marshal(result)
	if err != nil {
		return nil, 0, err
	}
	if len(data) > 1024*1024 {
		return nil, 0, errors.New("agent batches exceed size limit")
	}
	return data, len(result.Batches), nil
}
