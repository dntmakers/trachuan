package steprecipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"danny.vn/trachuan/internal/jsonstrict"
)

func CanonicalJSON(raw []byte) ([]byte, error) {
	if !jsonstrict.ValidUnicode(raw) {
		return nil, fmt.Errorf("invalid JSON Unicode")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := checkValue(dec, 0); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("invalid JSON")
	}
	var value any
	dec = json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode JSON: %w", err)
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode JSON: %w", err)
	}
	return canonical, nil
}

func checkValue(dec *json.Decoder, depth int) error {
	if depth > 64 {
		return fmt.Errorf("JSON nesting limit")
	}
	token, err := dec.Token()
	if err != nil {
		return fmt.Errorf("read JSON: %w", err)
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for dec.More() {
			keyToken, e := dec.Token()
			if e != nil {
				return fmt.Errorf("read key: %w", e)
			}
			key, ok := keyToken.(string)
			if !ok || seen[key] {
				return fmt.Errorf("duplicate JSON key")
			}
			seen[key] = true
			if e = checkValue(dec, depth+1); e != nil {
				return e
			}
		}
		end, e := dec.Token()
		if e != nil || end != json.Delim('}') {
			return fmt.Errorf("invalid JSON object")
		}
	case '[':
		for dec.More() {
			if e := checkValue(dec, depth+1); e != nil {
				return e
			}
		}
		end, e := dec.Token()
		if e != nil || end != json.Delim(']') {
			return fmt.Errorf("invalid JSON array")
		}
	default:
		return fmt.Errorf("invalid JSON value")
	}
	return nil
}
