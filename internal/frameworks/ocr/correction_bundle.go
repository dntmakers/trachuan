package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
)

const maxCorrectionEditBytes = 16 * 1024 * 1024

type correctionKey struct {
	VisionManifest      string `json:"vision_manifest"`
	SourceCheckManifest string `json:"source_check_manifest"`
	Recipe              string `json:"recipe"`
	Terms               string `json:"terms"`
	ModelID             string `json:"model_id"`
	Edits               string `json:"edits"`
}

func (k correctionKey) digest() (string, error) {
	for _, value := range []string{k.VisionManifest, k.SourceCheckManifest, k.Recipe, k.Terms, k.Edits} {
		if !validHex(value, 64) {
			return "", errors.New("invalid correction key")
		}
	}
	if !validAgentModel(k.ModelID) {
		return "", errors.New("invalid correction model")
	}
	data, err := json.Marshal(k)
	if err != nil {
		return "", err
	}
	return hashLine(data), nil
}

type correctionEvidence struct {
	SchemaVersion             int             `json:"schema_version"`
	RunID                     string          `json:"run_id"`
	CorrectionKey             string          `json:"correction_key"`
	ModelID                   string          `json:"model_id"`
	VisionManifestSHA256      string          `json:"vision_manifest_sha256"`
	SourceCheckManifestSHA256 string          `json:"source_check_manifest_sha256"`
	BatchesSHA256             string          `json:"batches_sha256"`
	Receipts                  []agentReceipt  `json:"receipts"`
	Replies                   []fileReference `json:"replies"`
	Edits                     fileReference   `json:"edits"`
	PagesSHA256               string          `json:"pages_sha256"`
}

type correctionManifest struct {
	SchemaVersion             int             `json:"schema_version"`
	Code                      string          `json:"code"`
	Version                   string          `json:"version"`
	PDFSHA256                 string          `json:"pdf_sha256"`
	VisionManifestSHA256      string          `json:"vision_manifest_sha256"`
	SourceCheckManifestSHA256 string          `json:"source_check_manifest_sha256"`
	Recipe                    fileReference   `json:"recipe"`
	TermsID                   string          `json:"terms_id"`
	TermsSHA256               string          `json:"terms_sha256"`
	Ledger                    ledgerPrefix    `json:"ledger"`
	Evidence                  fileReference   `json:"evidence"`
	Batches                   fileReference   `json:"batches"`
	Replies                   []fileReference `json:"replies"`
	Edits                     fileReference   `json:"edits"`
	PagesSHA256               string          `json:"pages_sha256"`
}

func validAgentModel(model string) bool {
	return model != "" && len(model) <= 256 && validCheckString(model)
}

func validSizedReference(ref fileReference, limit int64) bool {
	return validFileReference(ref) && ref.Size >= 1 && ref.Size <= limit
}

func validCorrectionReplies(replies []fileReference) bool {
	if len(replies) < 1 || len(replies) > 63 {
		return false
	}
	for _, ref := range replies {
		if !validSizedReference(ref, maxCorrectionReplyBytes) {
			return false
		}
	}
	return true
}

func encodeCorrectionEvidence(e correctionEvidence) ([]byte, error) {
	invalid := errors.New("invalid correction evidence")
	if e.SchemaVersion != 1 || !validHex(e.RunID, 32) || !validHex(e.CorrectionKey, 64) || !validAgentModel(e.ModelID) || !validHex(e.VisionManifestSHA256, 64) || !validHex(e.SourceCheckManifestSHA256, 64) || !validHex(e.BatchesSHA256, 64) || !validHex(e.PagesSHA256, 64) || !validSizedReference(e.Edits, maxCorrectionEditBytes) || !validCorrectionReplies(e.Replies) || len(e.Receipts) != len(e.Replies) {
		return nil, invalid
	}
	for i, receipt := range e.Receipts {
		ref := e.Replies[i]
		if receipt.Batch != i+1 || receipt.ModelID != e.ModelID || receipt.SHA256 != ref.SHA256 || receipt.Size != ref.Size {
			return nil, invalid
		}
		if _, err := utcTime(receipt.DispatchedAt); err != nil {
			return nil, invalid
		}
	}
	data, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	if len(data) > maxCheckEvidenceBytes || !validBundleJSON(data) {
		return nil, errors.New("correction evidence exceeds bounds")
	}
	return data, nil
}

func decodeCorrectionEvidence(raw []byte, run string) (correctionEvidence, error) {
	var e correctionEvidence
	if len(raw) > maxCheckEvidenceBytes || !validBundleJSON(raw) || json.Unmarshal(raw, &e) != nil {
		return correctionEvidence{}, errors.New("invalid correction evidence")
	}
	canonical, err := encodeCorrectionEvidence(e)
	if err != nil || !bytes.Equal(canonical, raw) || e.RunID != run {
		return correctionEvidence{}, errors.New("invalid correction evidence")
	}
	return e, nil
}

func encodeCorrectionManifest(m correctionManifest) ([]byte, string, error) {
	if !validManifestIdentity(m.SchemaVersion, m.Code, m.Version, m.PDFSHA256, m.TermsID, m.TermsSHA256, m.Recipe, m.Ledger) || !validHex(m.VisionManifestSHA256, 64) || !validHex(m.SourceCheckManifestSHA256, 64) || !validHex(m.PagesSHA256, 64) || !validSizedReference(m.Evidence, maxCheckEvidenceBytes) || !validSizedReference(m.Batches, maxBundleBatchesBytes) || !validSizedReference(m.Edits, maxCorrectionEditBytes) || !validCorrectionReplies(m.Replies) {
		return nil, "", errors.New("invalid correction manifest")
	}
	return encodeManifest(m)
}

func decodeCorrectionManifest(data []byte) (correctionManifest, error) {
	var m correctionManifest
	if !validBundleJSON(data) || json.Unmarshal(data, &m) != nil {
		return correctionManifest{}, errors.New("invalid correction manifest")
	}
	canonical, _, err := encodeCorrectionManifest(m)
	if err != nil || !bytes.Equal(canonical, data) {
		return correctionManifest{}, errors.New("noncanonical correction manifest")
	}
	return m, nil
}

func encodeCorrectionEditRows(rows []correctionEditRow) ([]byte, error) {
	var out bytes.Buffer
	for _, row := range rows {
		data, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		if out.Len()+len(data)+1 > maxCorrectionEditBytes {
			return nil, errors.New("correction edits exceed size limit")
		}
		out.Write(data)
		out.WriteByte('\n')
	}
	if out.Len() == 0 {
		return nil, errors.New("missing correction edits")
	}
	return out.Bytes(), nil
}
