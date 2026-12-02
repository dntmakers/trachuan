package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
)

type bundleCorrection struct {
	ManifestSHA256            string `json:"manifest_sha256"`
	SourceCheckManifestSHA256 string `json:"source_check_manifest_sha256"`
	CheckManifestSHA256       string `json:"check_manifest_sha256"`
}

type correctedSelection struct {
	SchemaVersion int               `json:"schema_version"`
	Code          string            `json:"code"`
	Version       string            `json:"version"`
	PDFSHA256     string            `json:"pdf_sha256"`
	Vision        bundleStatus      `json:"vision"`
	Checker       bundleStatus      `json:"checker"`
	Correction    *bundleCorrection `json:"correction"`
}

func (r correctedSelection) legacy() bundleSelection {
	return bundleSelection{SchemaVersion: 1, Code: r.Code, Version: r.Version, PDFSHA256: r.PDFSHA256, Vision: r.Vision, Checker: r.Checker}
}

func validBundleCorrection(r correctedSelection) bool {
	c := r.Correction
	if c == nil {
		return true
	}
	return r.Vision.Status == "verified" && validHex(c.ManifestSHA256, 64) && validHex(c.SourceCheckManifestSHA256, 64) && validHex(c.CheckManifestSHA256, 64) && c.SourceCheckManifestSHA256 != c.CheckManifestSHA256
}

func encodeSelection(rows []correctedSelection, version int) ([]byte, error) {
	legacy := make([]bundleSelection, len(rows))
	for i, row := range rows {
		if row.SchemaVersion != version || (version == 1 && row.Correction != nil) || !validBundleCorrection(row) {
			return nil, errors.New("invalid selection")
		}
		legacy[i] = row.legacy()
	}
	data, _, err := encodeBundleSelection(legacy)
	if err != nil || version == 1 {
		return data, err
	}
	if version != 2 {
		return nil, errors.New("unsupported selection version")
	}
	out := []byte{}
	for _, row := range rows {
		line, e := json.Marshal(row)
		if e != nil {
			return nil, e
		}
		if len(out)+len(line)+1 > maxSelectionBytes {
			return nil, errors.New("selection exceeds size limit")
		}
		out = append(append(out, line...), '\n')
	}
	return out, nil
}

func decodeSelection(data []byte, version int) ([]correctedSelection, error) {
	if version == 1 {
		legacy, err := decodeBundleSelection(data)
		if err != nil {
			return nil, err
		}
		rows := make([]correctedSelection, len(legacy))
		for i, row := range legacy {
			rows[i] = correctedSelection{SchemaVersion: 1, Code: row.Code, Version: row.Version, PDFSHA256: row.PDFSHA256, Vision: row.Vision, Checker: row.Checker}
		}
		return rows, nil
	}
	if version != 2 {
		return nil, errors.New("unsupported selection version")
	}
	rows := []correctedSelection{}
	if len(data) == 0 {
		return rows, nil
	}
	if len(data) > maxSelectionBytes || data[len(data)-1] != '\n' || !validJSONUnicode(data) {
		return nil, errors.New("invalid selection")
	}
	for _, line := range bytes.Split(data[:len(data)-1], []byte{'\n'}) {
		var row correctedSelection
		if !validBundleJSON(line) || json.Unmarshal(line, &row) != nil {
			return nil, errors.New("invalid selection")
		}
		rows = append(rows, row)
	}
	canonical, err := encodeSelection(rows, 2)
	if err != nil || !bytes.Equal(data, canonical) {
		return nil, errors.New("noncanonical selection")
	}
	return rows, nil
}
