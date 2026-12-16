package exactjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

func CheckRecipeEnvelope(raw []byte, maxDepth int, nullable bool, recipePaths ...[]string) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := checkEnvelopeValue(decoder, 0, maxDepth, nil, nullable, recipePaths); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("trailing JSON")
	}
	return nil
}

func checkEnvelopeValue(decoder *json.Decoder, depth, maxDepth int, path []string, nullable bool, recipePaths [][]string) error {
	for _, recipePath := range recipePaths {
		if equalPath(path, recipePath) {
			var recipe json.RawMessage
			if err := decoder.Decode(&recipe); err != nil {
				return err
			}
			if nullable && bytes.Equal(bytes.TrimSpace(recipe), []byte("null")) {
				return nil
			}
			if !ValidRecipe(recipe) {
				return fmt.Errorf("invalid recipe")
			}
			return nil
		}
	}
	if depth > maxDepth {
		return fmt.Errorf("JSON nesting limit")
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		for decoder.More() {
			key, keyErr := decoder.Token()
			if keyErr != nil {
				return keyErr
			}
			name, ok := key.(string)
			if !ok {
				return fmt.Errorf("invalid object key")
			}
			if err = checkEnvelopeValue(decoder, depth+1, maxDepth, append(path, name), nullable, recipePaths); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	case json.Delim('['):
		for decoder.More() {
			if err = checkEnvelopeValue(decoder, depth+1, maxDepth, append(path, "[]"), nullable, recipePaths); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	}
	return nil
}

func equalPath(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
