package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

type fileReference struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type ledgerPrefix struct {
	LedgerID string `json:"ledger_id"`
	Sequence int64  `json:"sequence"`
	SHA256   string `json:"sha256"`
}

type visionManifest struct {
	SchemaVersion int             `json:"schema_version"`
	Code          string          `json:"code"`
	Version       string          `json:"version"`
	PDFSHA256     string          `json:"pdf_sha256"`
	Recipe        fileReference   `json:"recipe"`
	TermsID       string          `json:"terms_id"`
	TermsSHA256   string          `json:"terms_sha256"`
	Ledger        ledgerPrefix    `json:"ledger"`
	Pages         fileReference   `json:"pages"`
	Images        []fileReference `json:"images"`
}

type checkManifest struct {
	SchemaVersion           int             `json:"schema_version"`
	Code                    string          `json:"code"`
	Version                 string          `json:"version"`
	PDFSHA256               string          `json:"pdf_sha256"`
	VisionManifestSHA256    string          `json:"vision_manifest_sha256,omitempty"`
	CorrectedManifestSHA256 string          `json:"corrected_manifest_sha256,omitempty"`
	Recipe                  fileReference   `json:"recipe"`
	TermsID                 string          `json:"terms_id"`
	TermsSHA256             string          `json:"terms_sha256"`
	Ledger                  ledgerPrefix    `json:"ledger"`
	Evidence                fileReference   `json:"evidence"`
	Batches                 *fileReference  `json:"batches,omitempty"`
	Replies                 []fileReference `json:"replies,omitempty"`
}

func validFileReference(ref fileReference) bool { return validHex(ref.SHA256, 64) && ref.Size >= 0 }
func validLedgerPrefix(p ledgerPrefix) bool {
	return validHex(p.LedgerID, 32) && p.Sequence >= 0 && validHex(p.SHA256, 64)
}
func validManifestIdentity(version int, code, edition, pdf, termsID, terms string, ref fileReference, ledger ledgerPrefix) bool {
	return version == 1 && code != "" && edition != "" && termsID != "" && utf8.ValidString(code) && utf8.ValidString(edition) && utf8.ValidString(termsID) && validHex(pdf, 64) && validHex(terms, 64) && validFileReference(ref) && validLedgerPrefix(ledger)
}

func encodeVisionManifest(v visionManifest) ([]byte, string, error) {
	if !validManifestIdentity(v.SchemaVersion, v.Code, v.Version, v.PDFSHA256, v.TermsID, v.TermsSHA256, v.Recipe, v.Ledger) || !validFileReference(v.Pages) || len(v.Images) == 0 {
		return nil, "", errors.New("invalid Vision manifest")
	}
	for _, image := range v.Images {
		if !validFileReference(image) {
			return nil, "", errors.New("invalid image reference")
		}
	}
	return encodeManifest(v)
}

func encodeCheckManifest(v checkManifest) ([]byte, string, error) {
	corrected := v.SchemaVersion == 3
	if !validManifestIdentity(1, v.Code, v.Version, v.PDFSHA256, v.TermsID, v.TermsSHA256, v.Recipe, v.Ledger) || validHex(v.VisionManifestSHA256, 64) == corrected || validHex(v.CorrectedManifestSHA256, 64) != corrected || (corrected && v.VisionManifestSHA256 != "") || (!corrected && v.CorrectedManifestSHA256 != "") || !validFileReference(v.Evidence) {
		return nil, "", errors.New("invalid check manifest")
	}
	switch v.SchemaVersion {
	case 1:
		if v.Batches != nil || v.Replies != nil {
			return nil, "", errors.New("unexpected agent check fields")
		}
	case 2, 3:
		if v.Batches == nil || !validFileReference(*v.Batches) || v.Batches.Size < 1 || v.Batches.Size > maxBundleBatchesBytes || len(v.Replies) < 1 || len(v.Replies) > 63 {
			return nil, "", errors.New("invalid agent check fields")
		}
		for _, ref := range v.Replies {
			if !validFileReference(ref) || ref.Size < 1 || ref.Size > maxCorrectionReplyBytes {
				return nil, "", errors.New("invalid agent reply reference")
			}
		}
	default:
		return nil, "", errors.New("invalid check manifest version")
	}
	return encodeManifest(v)
}

func encodeManifest(v any) ([]byte, string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, "", err
	}
	if !validBundleJSON(data) {
		return nil, "", errors.New("invalid manifest JSON")
	}
	return data, hashLine(data), nil
}

func validBundleJSON(data []byte) bool {
	value, err := parseProviderJSON(data, visionProvider)
	return err == nil && value.valid
}

func decodeVisionManifest(data []byte) (visionManifest, error) {
	var v visionManifest
	if !validBundleJSON(data) || json.Unmarshal(data, &v) != nil {
		return v, errors.New("invalid Vision manifest")
	}
	canonical, _, err := encodeVisionManifest(v)
	if err != nil || !bytes.Equal(canonical, data) {
		return v, errors.New("noncanonical Vision manifest")
	}
	return v, nil
}

func decodeCheckManifest(data []byte) (checkManifest, error) {
	var v checkManifest
	if !validBundleJSON(data) || json.Unmarshal(data, &v) != nil {
		return v, errors.New("invalid check manifest")
	}
	canonical, _, err := encodeCheckManifest(v)
	if err != nil || !bytes.Equal(canonical, data) {
		return v, errors.New("noncanonical check manifest")
	}
	return v, nil
}
