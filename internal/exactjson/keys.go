package exactjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

func checkKeyValue(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			key, keyErr := d.Token()
			name, ok := key.(string)
			if keyErr != nil || !ok || seen[foldedKey(name)] {
				return errors.New("invalid or aliased JSON key")
			}
			seen[foldedKey(name)] = true
			if err = checkKeyValue(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	case json.Delim('['):
		for d.More() {
			if err = checkKeyValue(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	return nil
}

func KeyObject(raw []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := checkKeyValue(d); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("trailing JSON")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errors.New("invalid JSON object")
	}
	return fields, nil
}

func ExactFieldNames(fields map[string]json.RawMessage, names []string) bool {
	for key := range fields {
		for _, name := range names {
			if key != name && strings.EqualFold(key, name) {
				return false
			}
		}
	}
	return true
}
