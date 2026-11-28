package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"golang.org/x/text/unicode/norm"
)

type checkCoverage struct {
	Page        int  `json:"page"`
	Readable    bool `json:"readable"`
	MissingText bool `json:"missing_text"`
}
type checkFinding struct {
	Page             int    `json:"page"`
	Kind             string `json:"kind"`
	OCR              string `json:"ocr"`
	PDF              string `json:"pdf"`
	Note             string `json:"note"`
	AffectsStructure string `json:"affects_structure"`
}
type validatedCheck struct {
	WrongDocument bool            `json:"wrong_document"`
	Coverage      []checkCoverage `json:"coverage"`
	Findings      []checkFinding  `json:"findings"`
	DroppedEqual  int             `json:"dropped_equal"`
	Verdict       string          `json:"verdict"`
}

func exactCheckObject(raw []byte, names ...string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil || len(fields) != len(names) {
		return nil, errors.New("invalid checker object")
	}
	for _, name := range names {
		if _, ok := fields[name]; !ok {
			return nil, errors.New("invalid checker field")
		}
	}
	return fields, nil
}
func readCheckValue[T any](raw json.RawMessage) (T, error) {
	var result *T
	if json.Unmarshal(raw, &result) != nil || result == nil {
		var zero T
		return zero, errors.New("invalid checker value")
	}
	return *result, nil
}
func checkArray(raw json.RawMessage) ([]json.RawMessage, error) {
	var result []json.RawMessage
	if json.Unmarshal(raw, &result) != nil || result == nil {
		return nil, errors.New("invalid checker array")
	}
	return result, nil
}
func collapseCheck(value string) string {
	return strings.Join(strings.Fields(norm.NFC.String(value)), " ")
}
func validCheckString(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func checkerText(data []byte) ([]byte, error) {
	if !validJSONUnicode(data) {
		return nil, errors.New("invalid checker response")
	}
	if _, err := steprecipe.CanonicalJSON(data); err != nil {
		return nil, errors.New("invalid checker response")
	}
	var message struct {
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if decodeProviderJSON(data, &message) != nil || message.StopReason != "end_turn" {
		return nil, errors.New("incomplete checker response")
	}
	text := ""
	for _, block := range message.Content {
		switch block.Type {
		case "thinking", "redacted_thinking":
		case "text":
			if text != "" || block.Text == "" {
				return nil, errors.New("invalid checker response")
			}
			text = block.Text
		default:
			return nil, errors.New("invalid checker response")
		}
	}
	if text == "" || !utf8.ValidString(text) {
		return nil, errors.New("invalid checker response")
	}
	raw := []byte(text)
	if !validJSONUnicode(raw) {
		return nil, errors.New("invalid checker result")
	}
	if _, err := steprecipe.CanonicalJSON(raw); err != nil {
		return nil, errors.New("invalid checker result")
	}
	return raw, nil
}

func validateCheckResponse(data []byte, pages []Page) (validatedCheck, error) {
	raw, err := checkerText(data)
	if err != nil {
		return validatedCheck{}, err
	}
	return validateCheckPayload(raw, pages)
}

func validateCheckPayload(raw []byte, pages []Page) (validatedCheck, error) {
	invalid := func() (validatedCheck, error) { return validatedCheck{}, errors.New("invalid checker result") }
	if len(pages) == 0 || !validJSONUnicode(raw) {
		return invalid()
	}
	if _, err := steprecipe.CanonicalJSON(raw); err != nil {
		return invalid()
	}
	fields, err := exactCheckObject(raw, "wrong_document", "coverage", "findings")
	if err != nil {
		return invalid()
	}
	wrong, err := readCheckValue[bool](fields["wrong_document"])
	if err != nil {
		return invalid()
	}
	coverageRaw, err := checkArray(fields["coverage"])
	if err != nil || len(coverageRaw) != len(pages) {
		return invalid()
	}
	result := validatedCheck{WrongDocument: wrong, Coverage: make([]checkCoverage, 0, len(pages)), Findings: []checkFinding{}}
	seen := make([]bool, len(pages))
	missingFlags := make([]bool, len(pages))
	for _, item := range coverageRaw {
		m, e := exactCheckObject(item, "page", "readable", "missing_text")
		if e != nil {
			return invalid()
		}
		number, e1 := readCheckValue[int](m["page"])
		readable, e2 := readCheckValue[bool](m["readable"])
		missing, e3 := readCheckValue[bool](m["missing_text"])
		if e1 != nil || e2 != nil || e3 != nil || number < 1 || number > len(pages) || seen[number-1] || !readable {
			return invalid()
		}
		seen[number-1] = true
		missingFlags[number-1] = missing
		result.Coverage = append(result.Coverage, checkCoverage{Page: number, Readable: readable, MissingText: missing})
	}
	findingsRaw, err := checkArray(fields["findings"])
	if err != nil {
		return invalid()
	}
	missingFound := make([]bool, len(pages))
	for _, item := range findingsRaw {
		finding, e := decodeCheckFinding(item, pages)
		if e != nil {
			return invalid()
		}
		if finding.Kind == "missing_text" {
			missingFound[finding.Page-1] = true
		}
		if finding.Kind != "missing_text" && collapseCheck(finding.OCR) == collapseCheck(finding.PDF) {
			result.DroppedEqual++
			continue
		}
		result.Findings = append(result.Findings, finding)
	}
	missingCount := 0
	for i, flag := range missingFlags {
		if flag != missingFound[i] {
			return invalid()
		}
		if flag {
			missingCount++
		}
	}
	switch {
	case wrong || missingCount*10 > len(pages):
		result.Verdict = "rejected"
	case len(result.Findings) > 0:
		result.Verdict = "flagged"
	default:
		result.Verdict = "clean"
	}
	return result, nil
}

func encodeValidatedCheck(result validatedCheck) ([]byte, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return nil, errors.New("cannot encode validated check")
	}
	return bytes.Clone(data), nil
}
