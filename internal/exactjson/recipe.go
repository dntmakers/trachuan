package exactjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"unicode"
)

func foldedKey(key string) string {
	out := make([]rune, 0, len(key))
	for _, r := range key {
		least := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			if next < least {
				least = next
			}
		}
		out = append(out, least)
	}
	return string(out)
}

func noFoldCollisions(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		seen := make(map[string]bool, len(v))
		for key, child := range v {
			folded := foldedKey(key)
			if seen[folded] || !noFoldCollisions(child) {
				return false
			}
			seen[folded] = true
		}
	case []any:
		for _, child := range v {
			if !noFoldCollisions(child) {
				return false
			}
		}
	}
	return true
}

func strictJSON(raw []byte) ([]byte, error) {
	canonical, err := CanonicalJSON(raw)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(canonical))
	decoder.UseNumber()
	var value any
	if err = decoder.Decode(&value); err != nil || !noFoldCollisions(value) {
		return nil, errors.New("invalid JSON key aliases")
	}
	return canonical, nil
}

func Object(raw []byte) (map[string]json.RawMessage, error) {
	canonical, err := strictJSON(raw)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(canonical, &fields); err != nil || fields == nil {
		return nil, errors.New("invalid JSON object")
	}
	return fields, nil
}

func recipeKeys(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		seen := make(map[string]bool, len(v))
		for key, child := range v {
			folded := make([]byte, len(key))
			for i := range key {
				c := key[i]
				if c < 0x20 || c > 0x7e {
					return false
				}
				if c >= 'A' && c <= 'Z' {
					c += 'a' - 'A'
				}
				folded[i] = c
			}
			name := string(folded)
			if seen[name] || !recipeKeys(child) {
				return false
			}
			seen[name] = true
		}
	case []any:
		for _, child := range v {
			if !recipeKeys(child) {
				return false
			}
		}
	}
	return true
}

func PrintableKeys(raw []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	return decoder.Decode(&value) == nil && recipeKeys(value)
}

func ValidRecipe(raw []byte) bool {
	if !EqualJSON(raw, raw) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return false
	}
	_, ok := value.(map[string]any)
	return ok && recipeKeys(value)
}
