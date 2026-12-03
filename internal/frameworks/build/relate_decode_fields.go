package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"danny.vn/trachuan/internal/frameworks/relate"
)

func decodeTypedTarget(raw json.RawMessage) (*relate.Key, *relate.LawKey, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return nil, nil, err
	}
	_, hasCode := fields["code"]
	_, hasCountry := fields["country"]
	if hasCode && !hasCountry {
		key, err := decodeControlKeyFields(fields)
		if err != nil {
			return nil, nil, err
		}
		return &key, nil, nil
	}
	if hasCountry && !hasCode {
		law, err := decodeLawKeyFields(fields)
		if err != nil {
			return nil, nil, err
		}
		return nil, &law, nil
	}
	return nil, nil, fmt.Errorf("unknown edge field")
}

func decodeControlKey(raw json.RawMessage) (relate.Key, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return relate.Key{}, err
	}
	return decodeControlKeyFields(fields)
}

func decodeControlKeyFields(fields map[string]json.RawMessage) (relate.Key, error) {
	for key := range fields {
		switch key {
		case "code", "version", "citation":
		default:
			return relate.Key{}, fmt.Errorf("unknown edge field")
		}
	}
	for _, key := range []string{"code", "version", "citation"} {
		if _, ok := fields[key]; !ok {
			return relate.Key{}, fmt.Errorf("missing edge field")
		}
	}
	code, err := decodeStringField(fields["code"])
	if err != nil {
		return relate.Key{}, err
	}
	version, err := decodeStringField(fields["version"])
	if err != nil {
		return relate.Key{}, err
	}
	citation, err := decodeStringField(fields["citation"])
	if err != nil {
		return relate.Key{}, err
	}
	return relate.Key{Code: code, Version: version, Citation: citation}, nil
}

func decodeLawKeyFields(fields map[string]json.RawMessage) (relate.LawKey, error) {
	for key := range fields {
		switch key {
		case "country", "key", "anchor":
		default:
			return relate.LawKey{}, fmt.Errorf("unknown edge field")
		}
	}
	for _, key := range []string{"country", "key", "anchor"} {
		if _, ok := fields[key]; !ok {
			return relate.LawKey{}, fmt.Errorf("missing edge field")
		}
	}
	country, err := decodeStringField(fields["country"])
	if err != nil {
		return relate.LawKey{}, err
	}
	key, err := decodeStringField(fields["key"])
	if err != nil {
		return relate.LawKey{}, err
	}
	anchor, err := decodeStringField(fields["anchor"])
	if err != nil {
		return relate.LawKey{}, err
	}
	return relate.LawKey{Country: country, Key: key, Anchor: anchor}, nil
}

func decodeLegacyEvidence(raw json.RawMessage) (*relate.Evidence, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return nil, err
	}
	for key := range fields {
		switch key {
		case "value", "requires":
		default:
			return nil, fmt.Errorf("unknown edge field")
		}
	}
	for _, key := range []string{"value", "requires"} {
		if _, ok := fields[key]; !ok {
			return nil, fmt.Errorf("missing edge field")
		}
	}
	value, err := decodeStringField(fields["value"])
	if err != nil {
		return nil, err
	}
	requires, err := decodeStringSliceField(fields["requires"])
	if err != nil {
		return nil, err
	}
	return &relate.Evidence{Value: value, Requires: requires}, nil
}

func decodeTypedEvidence(raw json.RawMessage, kind string, requireTextSource bool) (*relate.TypedEvidence, error) {
	fields, err := decodeObjectMap(raw)
	if err != nil {
		return nil, err
	}
	for key := range fields {
		switch key {
		case "value", "requires":
		case "text_source":
			if !requireTextSource {
				return nil, fmt.Errorf("edges/2 evidence forbids text_source")
			}
		default:
			return nil, fmt.Errorf("unknown edge field")
		}
	}
	for _, key := range []string{"value", "requires"} {
		if _, ok := fields[key]; !ok {
			return nil, fmt.Errorf("missing edge field")
		}
	}
	value, err := decodeStringField(fields["value"])
	if err != nil {
		return nil, err
	}
	if value == "" {
		return nil, fmt.Errorf("empty edge evidence")
	}
	requires, err := decodeStringSliceField(fields["requires"])
	if err != nil {
		return nil, err
	}
	if kind == "control_law" && len(requires) != 0 {
		return nil, fmt.Errorf("control_law evidence requires must be empty")
	}
	ev := &relate.TypedEvidence{
		Value:         value,
		Requires:      requires,
		HasTextSource: requireTextSource,
	}
	if requireTextSource {
		rawTextSource, ok := fields["text_source"]
		if !ok {
			return nil, fmt.Errorf("edges/3 evidence requires text_source")
		}
		textSource, err := decodeEvidenceTextSource(rawTextSource)
		if err != nil {
			return nil, err
		}
		if kind == "control_law" && textSource != nil {
			return nil, fmt.Errorf("control_law evidence text_source must be null")
		}
		ev.TextSource = textSource
	}
	return ev, nil
}

func decodeEvidenceTextSource(raw json.RawMessage) (*string, error) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	value, ok := decodeJSONString(trimmed)
	if !ok || (value != "ocr" && value != "ocr_agent_corrected") {
		return nil, fmt.Errorf("invalid evidence text_source")
	}
	return &value, nil
}

func splitEdgeLines(data []byte) ([][]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	if data[len(data)-1] != '\n' {
		return nil, fmt.Errorf("edges artifact missing final newline")
	}
	rawLines := bytes.Split(data[:len(data)-1], []byte("\n"))
	lines := make([][]byte, 0, len(rawLines))
	for _, line := range rawLines {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			return nil, fmt.Errorf("empty edge line")
		}
		if len(trimmed) != len(line) {
			return nil, fmt.Errorf("edge line has surrounding whitespace")
		}
		lines = append(lines, line)
	}
	return lines, nil
}

func decodeUniqueObject(data []byte) (map[string]json.RawMessage, error) {
	if err := checkUniqueJSONKeys(data); err != nil {
		return nil, err
	}
	return decodeObjectMap(data)
}

func checkUniqueJSONKeys(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("invalid edge JSON")
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return fmt.Errorf("invalid edge JSON")
				}
				key, ok := keyTok.(string)
				if !ok {
					return fmt.Errorf("invalid edge JSON")
				}
				if seen[key] {
					return fmt.Errorf("duplicate edge field")
				}
				seen[key] = true
				if err := walk(); err != nil {
					return err
				}
			}
		case '[':
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("invalid edge JSON")
		}
		if _, err := dec.Token(); err != nil {
			return fmt.Errorf("invalid edge JSON")
		}
		return nil
	}
	if err := walk(); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("trailing data after edge JSON")
	}
	return nil
}

func decodeObjectMap(raw json.RawMessage) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, fmt.Errorf("invalid edge JSON")
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &out); err != nil || out == nil {
		return nil, fmt.Errorf("invalid edge JSON")
	}
	return out, nil
}

func decodeStringField(raw json.RawMessage) (string, error) {
	value, ok := decodeJSONString(raw)
	if !ok {
		return "", fmt.Errorf("invalid edge JSON")
	}
	return value, nil
}

func decodeBoolField(raw json.RawMessage) (bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("true")) {
		return true, nil
	}
	if bytes.Equal(trimmed, []byte("false")) {
		return false, nil
	}
	return false, fmt.Errorf("invalid edge JSON")
}

func decodeStringSliceField(raw json.RawMessage) ([]string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, fmt.Errorf("invalid edge JSON")
	}
	var rawItems []json.RawMessage
	if err := json.Unmarshal(trimmed, &rawItems); err != nil {
		return nil, fmt.Errorf("invalid edge JSON")
	}
	out := make([]string, len(rawItems))
	for i, item := range rawItems {
		s, ok := decodeJSONString(item)
		if !ok {
			return nil, fmt.Errorf("invalid edge JSON")
		}
		out[i] = s
	}
	return out, nil
}
