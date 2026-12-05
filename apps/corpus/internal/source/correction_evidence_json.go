package source

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

type CorrectionEvidenceGroup struct {
	Fields []string `json:"fields"`
	Key    string   `json:"key,omitempty"`
	Anchor string   `json:"anchor,omitempty"`
	URL    string   `json:"url,omitempty"`
	Quote  string   `json:"quote"`
}

type correctionEvidenceMapping struct {
	Key    string `json:"key,omitempty"`
	Anchor string `json:"anchor,omitempty"`
	URL    string `json:"url,omitempty"`
	Quote  string `json:"quote"`
}

func (e CorrectionEvidence) MarshalJSON() ([]byte, error) {
	if e.Sequence == nil {
		return json.Marshal(correctionEvidenceMapping{e.Key, e.Anchor, e.URL, e.Quote})
	}
	if e.Key != "" || e.Anchor != "" || e.URL != "" || e.Quote != "" {
		return nil, fmt.Errorf("sequence evidence has mapping fields")
	}
	groups := make([]CorrectionEvidenceGroup, len(e.Sequence))
	copy(groups, e.Sequence)
	for i := range groups {
		if groups[i].Fields == nil {
			return nil, fmt.Errorf("missing evidence fields")
		}
		groups[i].Fields = append([]string{}, groups[i].Fields...)
		sort.Slice(groups[i].Fields, func(a, b int) bool { return correctionFieldLess(groups[i].Fields[a], groups[i].Fields[b]) })
	}
	sort.Slice(groups, func(i, j int) bool {
		a, b := groups[i], groups[j]
		if len(a.Fields) > 0 && len(b.Fields) > 0 && a.Fields[0] != b.Fields[0] {
			return correctionFieldLess(a.Fields[0], b.Fields[0])
		}
		if len(a.Fields) != len(b.Fields) && (len(a.Fields) == 0 || len(b.Fields) == 0) {
			return len(a.Fields) == 0
		}
		if a.Key != b.Key {
			return a.Key < b.Key
		}
		if a.Anchor != b.Anchor {
			return a.Anchor < b.Anchor
		}
		if a.URL != b.URL {
			return a.URL < b.URL
		}
		return a.Quote < b.Quote
	})
	return json.Marshal(groups)
}

func correctionFieldLess(a, b string) bool {
	order := func(s string) int {
		switch s {
		case "status_class":
			return 0
		case "eff_from":
			return 1
		case "eff_to":
			return 2
		case "eligible":
			return 3
		case "hold":
			return 4
		default:
			return 5
		}
	}
	x, y := order(a), order(b)
	if x != y {
		return x < y
	}
	return a < b
}

func (e *CorrectionEvidence) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return fmt.Errorf("decode correction evidence: %w", err)
	}
	var result CorrectionEvidence
	var group CorrectionEvidenceGroup
	switch tok {
	case json.Delim('{'):
		group, err = decodeEvidenceObject(dec, false)
		if err != nil {
			return err
		}
		result.Key, result.Anchor, result.URL, result.Quote = group.Key, group.Anchor, group.URL, group.Quote
	case json.Delim('['):
		result.Sequence = []CorrectionEvidenceGroup{}
		for dec.More() {
			tok, err = dec.Token()
			if err != nil {
				return fmt.Errorf("decode evidence group: %w", err)
			}
			if tok != json.Delim('{') {
				return fmt.Errorf("evidence group must be an object")
			}
			group, err = decodeEvidenceObject(dec, true)
			if err != nil {
				return err
			}
			result.Sequence = append(result.Sequence, group)
		}
		if _, err = dec.Token(); err != nil {
			return fmt.Errorf("close evidence array: %w", err)
		}
	default:
		return fmt.Errorf("correction evidence must be an object or array")
	}
	if _, err = dec.Token(); err != io.EOF {
		if err != nil {
			return fmt.Errorf("decode trailing evidence: %w", err)
		}
		return fmt.Errorf("trailing correction evidence")
	}
	*e = result
	return nil
}

func decodeEvidenceObject(dec *json.Decoder, sequence bool) (CorrectionEvidenceGroup, error) {
	var group CorrectionEvidenceGroup
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return group, fmt.Errorf("decode evidence field: %w", err)
		}
		name, ok := tok.(string)
		if !ok || seen[name] {
			return group, fmt.Errorf("duplicate or invalid evidence field %q", name)
		}
		seen[name] = true
		var raw json.RawMessage
		if err = dec.Decode(&raw); err != nil {
			return group, fmt.Errorf("decode evidence %s: %w", name, err)
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return group, fmt.Errorf("null evidence %s", name)
		}
		var target any
		switch name {
		case "fields":
			if !sequence {
				return group, fmt.Errorf("unknown evidence field %q", name)
			}
			var fields []json.RawMessage
			if err = json.Unmarshal(raw, &fields); err != nil {
				return group, fmt.Errorf("decode evidence fields: %w", err)
			}
			group.Fields = make([]string, 0, len(fields))
			for _, field := range fields {
				if bytes.Equal(bytes.TrimSpace(field), []byte("null")) {
					return group, fmt.Errorf("null evidence field name")
				}
				var value string
				if err = json.Unmarshal(field, &value); err != nil {
					return group, fmt.Errorf("decode evidence field name: %w", err)
				}
				group.Fields = append(group.Fields, value)
			}
			continue
		case "key":
			target = &group.Key
		case "anchor":
			target = &group.Anchor
		case "url":
			target = &group.URL
		case "quote":
			target = &group.Quote
		default:
			return group, fmt.Errorf("unknown evidence field %q", name)
		}
		if err = json.Unmarshal(raw, target); err != nil {
			return group, fmt.Errorf("decode evidence %s: %w", name, err)
		}
	}
	if _, err := dec.Token(); err != nil {
		return group, fmt.Errorf("close evidence object: %w", err)
	}
	if sequence && !seen["fields"] {
		return group, fmt.Errorf("missing evidence fields")
	}
	return group, nil
}
