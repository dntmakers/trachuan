package ocr

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"danny.vn/trachuan/internal/jsonstrict"
)

type reviewFinding struct {
	FindingSHA256 string `json:"finding_sha256"`
	Page          int    `json:"page"`
	Kind          string `json:"kind"`
}
type reviewDocument struct {
	SchemaVersion       int             `json:"schema_version"`
	Code                string          `json:"code"`
	Version             string          `json:"version"`
	PDFSHA256           string          `json:"pdf_sha256"`
	CheckManifestSHA256 string          `json:"check_manifest_sha256"`
	Findings            []reviewFinding `json:"findings"`
}

func findingDigest(f checkFinding) (string, error) {
	for _, value := range []string{f.Kind, f.OCR, f.PDF, f.Note, f.AffectsStructure} {
		if !jsonstrict.ValidString(value) {
			return "", errors.New("invalid finding Unicode")
		}
	}
	data, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	if !validBundleJSON(data) {
		return "", errors.New("invalid finding")
	}
	return hashLine(data), nil
}
func blockingFinding(f checkFinding) bool {
	return f.Kind == "article_label" || f.Kind == "document_number" || ((f.Kind == "missing_text" || f.Kind == "extra_text") && (f.AffectsStructure == "yes" || f.AffectsStructure == "uncertain"))
}
func blockingFindings(findings []checkFinding) ([]reviewFinding, error) {
	result := []reviewFinding{}
	seen := map[string]bool{}
	for _, f := range findings {
		digest, err := findingDigest(f)
		if err != nil {
			return nil, err
		}
		if seen[digest] {
			return nil, errors.New("duplicate checker finding")
		}
		seen[digest] = true
		if blockingFinding(f) {
			result = append(result, reviewFinding{digest, f.Page, f.Kind})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Page != result[j].Page {
			return result[i].Page < result[j].Page
		}
		return result[i].FindingSHA256 < result[j].FindingSHA256
	})
	return result, nil
}
func reviewQueue(b waiverBinding, findings []checkFinding) ([]byte, error) {
	f, err := blockingFindings(findings)
	if err != nil {
		return nil, err
	}
	return json.Marshal(reviewDocument{1, b.Code, b.Version, b.PDFSHA256, b.CheckManifestSHA256, f})
}

type boundCheck struct {
	binding waiverBinding
	result  *validatedCheck
}

func newBoundCheck(manifest checkManifest, digest string, result *validatedCheck) *boundCheck {
	return &boundCheck{binding: waiverBinding{Code: manifest.Code, Version: manifest.Version, PDFSHA256: manifest.PDFSHA256, CheckManifestSHA256: digest}, result: result}
}

func checkUsable(bound *boundCheck, pageCount int, file *waiverFile) (bool, error) {
	if bound == nil || bound.result == nil || !validHex(bound.binding.CheckManifestSHA256, 64) {
		return false, nil
	}
	b, check := bound.binding, bound.result
	findings, err := blockingFindings(check.Findings)
	if err != nil {
		return false, err
	}
	var selected *waiverEdition
	if file != nil {
		for i := range file.Waivers {
			w := &file.Waivers[i]
			if w.Code == b.Code && w.Version == b.Version && w.PDFSHA256 == b.PDFSHA256 && w.CheckManifestSHA256 == b.CheckManifestSHA256 {
				selected = w
				break
			}
		}
	}
	if selected != nil {
		expected := map[string]bool{}
		for _, f := range findings {
			expected[f.FindingSHA256] = true
		}
		if len(expected) == 0 || len(selected.Findings) != len(expected) {
			return false, errors.New("invalid waiver coverage")
		}
		for _, f := range selected.Findings {
			if !validHex(f.FindingSHA256, 64) || !expected[f.FindingSHA256] || strings.TrimSpace(f.PageReading) == "" || strings.TrimSpace(f.Rationale) == "" {
				return false, errors.New("invalid waiver finding")
			}
			delete(expected, f.FindingSHA256)
		}
	}
	if !checkComplete(check, pageCount) {
		return false, nil
	}
	return len(findings) == 0 || selected != nil, nil
}

func checkComplete(check *validatedCheck, pageCount int) bool {
	if check.WrongDocument || (check.Verdict != "clean" && check.Verdict != "flagged") || pageCount < 1 || len(check.Coverage) != pageCount {
		return false
	}
	seen := make([]bool, pageCount)
	for _, c := range check.Coverage {
		if c.Page < 1 || c.Page > pageCount || seen[c.Page-1] || !c.Readable {
			return false
		}
		seen[c.Page-1] = true
	}
	return true
}
