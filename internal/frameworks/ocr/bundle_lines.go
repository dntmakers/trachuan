package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

const maxSelectionBytes = 16 * 1024 * 1024

type bundlePage struct {
	Page        int    `json:"page"`
	Text        string `json:"text"`
	ImageSHA256 string `json:"image_sha256"`
}

type bundleStatus struct {
	Status         string  `json:"status"`
	ManifestSHA256 *string `json:"manifest_sha256"`
}

type bundleSelection struct {
	SchemaVersion int          `json:"schema_version"`
	Code          string       `json:"code"`
	Version       string       `json:"version"`
	PDFSHA256     string       `json:"pdf_sha256"`
	Vision        bundleStatus `json:"vision"`
	Checker       bundleStatus `json:"checker"`
}

func encodeBundlePages(rows []bundlePage) ([]byte, string, error) {
	var out []byte
	nonempty := false
	for i, row := range rows {
		if row.Page != i+1 || !validPageText(row.Text) || !validHex(row.ImageSHA256, 64) {
			return nil, "", errors.New("invalid page")
		}
		if hasPageReading(row.Text) {
			nonempty = true
		}
		data, err := json.Marshal(row)
		if err != nil {
			return nil, "", err
		}
		out = append(append(out, data...), '\n')
	}
	if !nonempty {
		return nil, "", errors.New("no nonempty page")
	}
	return out, hashLine(out), nil
}

func decodeBundlePages(data []byte) ([]bundlePage, error) {
	var rows []bundlePage
	if len(data) == 0 || data[len(data)-1] != '\n' || !validJSONUnicode(data) {
		return nil, errors.New("invalid pages")
	}
	for _, line := range bytes.Split(data[:len(data)-1], []byte{'\n'}) {
		var row bundlePage
		if !validBundleJSON(line) || json.Unmarshal(line, &row) != nil {
			return nil, errors.New("invalid page")
		}
		rows = append(rows, row)
	}
	canonical, _, err := encodeBundlePages(rows)
	if err != nil || !bytes.Equal(data, canonical) {
		return nil, errors.New("noncanonical pages")
	}
	return rows, nil
}

func validBundleStatus(s bundleStatus) bool {
	switch s.Status {
	case "verified":
		return s.ManifestSHA256 != nil && validHex(*s.ManifestSHA256, 64)
	case "missing", "invalid":
		return s.ManifestSHA256 == nil
	default:
		return false
	}
}

func encodeBundleSelection(rows []bundleSelection) ([]byte, string, error) {
	out := []byte{}
	for i, row := range rows {
		if row.SchemaVersion != 1 || row.Code == "" || row.Version == "" || !utf8.ValidString(row.Code) || !utf8.ValidString(row.Version) || !validHex(row.PDFSHA256, 64) || !validBundleStatus(row.Vision) || !validBundleStatus(row.Checker) {
			return nil, "", errors.New("invalid selection")
		}
		if i > 0 && (rows[i-1].Code > row.Code || (rows[i-1].Code == row.Code && rows[i-1].Version >= row.Version)) {
			return nil, "", errors.New("unordered selection")
		}
		data, err := json.Marshal(row)
		if err != nil {
			return nil, "", err
		}
		if len(out)+len(data)+1 > maxSelectionBytes {
			return nil, "", errors.New("selection exceeds size limit")
		}
		out = append(append(out, data...), '\n')
	}
	return out, hashLine(out), nil
}

func decodeBundleSelection(data []byte) ([]bundleSelection, error) {
	rows := []bundleSelection{}
	if len(data) == 0 {
		return rows, nil
	}
	if data[len(data)-1] != '\n' || !validJSONUnicode(data) {
		return nil, errors.New("invalid selection")
	}
	for _, line := range bytes.Split(data[:len(data)-1], []byte{'\n'}) {
		var row bundleSelection
		if !validBundleJSON(line) || json.Unmarshal(line, &row) != nil {
			return nil, errors.New("invalid selection")
		}
		rows = append(rows, row)
	}
	canonical, _, err := encodeBundleSelection(rows)
	if err != nil || !bytes.Equal(data, canonical) {
		return nil, errors.New("noncanonical selection")
	}
	return rows, nil
}

func validateBundlePageImages(rows []bundlePage, manifest visionManifest) error {
	if len(rows) != len(manifest.Images) {
		return errors.New("page and image count mismatch")
	}
	for i, row := range rows {
		if row.ImageSHA256 != manifest.Images[i].SHA256 {
			return errors.New("page image digest mismatch")
		}
	}
	return nil
}
