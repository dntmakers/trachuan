package extract

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
)

type bodyExtract struct {
	Version        int               `json:"version"`
	Key            string            `json:"key"`
	RecipeSHA256   string            `json:"recipe_sha256"`
	Inputs         bodyInputs        `json:"inputs"`
	TextSource     string            `json:"text_source"`
	TextComplete   bool              `json:"text_complete"`
	Provisions     []provision       `json:"provisions"`
	Locators       map[string]string `json:"locators"`
	Gaps           []stage.Gap       `json:"gaps"`
	DetectorInputs detectorInputsV1  `json:"detector_inputs"`
}

func (r bodyExtract) validate(detector []byte) error {
	return r.validateForSource(detector, r.TextSource)
}

func (r bodyExtract) validateForSource(detector []byte, selectedSource string) error {
	parts := strings.Split(r.Key, ":")
	if r.Version != 1 || !validSelectionHash(r.RecipeSHA256) || len(parts) != 3 || parts[0] != "vn" || (parts[1] != "vbpl" && parts[1] != "chinhphu") || parts[2] == "" || r.Inputs.Members == nil || r.Inputs.Candidates == nil || r.Provisions == nil || r.Locators == nil || r.Gaps == nil {
		return fmt.Errorf("invalid body extract")
	}
	if err := validateBodyInputs(r.Inputs); err != nil {
		return err
	}
	switch r.TextSource {
	case "none", "source_tree", "html_transcription", "ocr":
	default:
		return fmt.Errorf("invalid body source")
	}
	if _, err := fetch.DecodeDetectorInputsV1(detector, selectedSource); err != nil {
		return fmt.Errorf("invalid detector inputs: %w", err)
	}
	if r.DetectorInputs.OCRCheck.State == "checked" {
		detail := r.DetectorInputs.OCRCheck.OCRCheckDetails
		if r.Inputs.OCR == nil || detail == nil || r.Inputs.OCR.Engine != detail.EngineID || r.Inputs.OCR.TextSHA256 != detail.TextSHA256 || r.Inputs.OCR.CheckSHA256 != detail.ResultSHA256 {
			return fmt.Errorf("OCR identity conflicts with detector")
		}
		found := false
		for _, member := range r.Inputs.Members {
			if member.Role == "pdf" && member.ContentSHA256 != nil && *member.ContentSHA256 == detail.PDFSHA256 {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("missing OCR PDF member")
		}
	} else if r.Inputs.OCR != nil {
		return fmt.Errorf("OCR identity lacks checked detector")
	}
	return nil
}

func (r bodyExtract) encode() ([]byte, string, error) {
	detector, err := json.Marshal(r.DetectorInputs)
	if err != nil {
		return nil, "", fmt.Errorf("encode detector inputs: %w", err)
	}
	if err = r.validate(detector); err != nil {
		return nil, "", err
	}
	canonical, err := canonicalBodyObject(r)
	if err != nil {
		return nil, "", err
	}
	data := []byte(canonical)
	return data, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
