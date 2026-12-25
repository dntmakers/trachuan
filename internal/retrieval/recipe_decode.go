package retrieval

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"

	"danny.vn/trachuan/internal/exactjson"
)

func DecodeRecipe(raw []byte) (Recipe, error) {
	invalid := errors.New("invalid retrieval recipe")
	var r Recipe
	if !utf8.Valid(raw) || !exactjson.ValidRecipe(raw) || json.Unmarshal(raw, &r) != nil {
		return Recipe{}, invalid
	}
	encoded, err := r.JSON()
	if err != nil {
		return Recipe{}, invalid
	}
	supplied, err := decodeJSONNode(raw)
	if err != nil {
		return Recipe{}, invalid
	}
	known, err := decodeJSONNode(encoded)
	if err != nil || !sameJSONNode(supplied, known) || !exactjson.MatchesJSON(raw, r) {
		return Recipe{}, invalid
	}
	return r, nil
}

type jsonNode struct {
	kind   json.Delim
	fields map[string]*jsonNode
}

func decodeJSONNode(raw []byte) (*jsonNode, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	root, err := readJSONNode(decoder)
	if err != nil {
		return nil, err
	}
	if _, err = decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing JSON data")
	}
	return root, nil
}

func readJSONNode(decoder *json.Decoder) (*jsonNode, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch value := token.(type) {
	case nil:
		return nil, errors.New("null JSON value")
	case json.Delim:
		if value != '{' {
			return nil, errors.New("unexpected JSON array")
		}
		object := &jsonNode{kind: value, fields: map[string]*jsonNode{}}
		for decoder.More() {
			key, keyErr := decoder.Token()
			name, isName := key.(string)
			if keyErr != nil || !isName || object.fields[name] != nil {
				return nil, errors.New("invalid or duplicate JSON key")
			}
			if object.fields[name], err = readJSONNode(decoder); err != nil {
				return nil, err
			}
		}
		if _, err = decoder.Token(); err != nil {
			return nil, err
		}
		return object, nil
	default:
		return &jsonNode{}, nil
	}
}

func sameJSONNode(a, b *jsonNode) bool {
	if a.kind != b.kind || len(a.fields) != len(b.fields) {
		return false
	}
	for name, field := range a.fields {
		other, ok := b.fields[name]
		if !ok || !sameJSONNode(field, other) {
			return false
		}
	}
	return true
}
