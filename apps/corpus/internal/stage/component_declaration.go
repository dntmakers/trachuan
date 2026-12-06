package stage

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"

	"danny.vn/trachuan/apps/corpus/internal/source"
)

type DOCXAppendixDeclaration struct {
	RegistryYAML       string `json:"registry_yaml"`
	RegistrySHA256     string `json:"registry_sha256"`
	BodyRecipeSHA256   string `json:"body_recipe_sha256"`
	ParserRecipeSHA256 string `json:"parser_recipe_sha256"`
}

func (d *DOCXAppendixDeclaration) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return fmt.Errorf("component declaration must be an object")
	}
	fields := make(map[string]string)
	for decoder.More() {
		token, err = decoder.Token()
		if err != nil {
			return err
		}
		name, ok := token.(string)
		if !ok {
			return fmt.Errorf("invalid declaration field")
		}
		if _, exists := fields[name]; exists {
			return fmt.Errorf("duplicate declaration field %q", name)
		}
		switch name {
		case "registry_yaml", "registry_sha256", "body_recipe_sha256", "parser_recipe_sha256":
		default:
			return fmt.Errorf("unknown declaration field %q", name)
		}
		var raw json.RawMessage
		if err = decoder.Decode(&raw); err != nil {
			return err
		}
		var value string
		if bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, &value) != nil {
			return fmt.Errorf("invalid declaration field %q", name)
		}
		fields[name] = value
	}
	if _, err = decoder.Token(); err != nil {
		return err
	}
	if _, err = decoder.Token(); err != io.EOF {
		return fmt.Errorf("trailing declaration data")
	}
	if len(fields) != 4 {
		return fmt.Errorf("missing declaration fields")
	}
	value := DOCXAppendixDeclaration{RegistryYAML: fields["registry_yaml"], RegistrySHA256: fields["registry_sha256"], BodyRecipeSHA256: fields["body_recipe_sha256"], ParserRecipeSHA256: fields["parser_recipe_sha256"]}
	if err = ValidateComponentDeclaration(&value); err != nil {
		return err
	}
	*d = value
	return nil
}

func validateComponentSnapshotJSON(data []byte) error {
	if !utf8.Valid(data) {
		return fmt.Errorf("invalid snapshot UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := consumeComponentValue(decoder, 1); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("trailing snapshot JSON")
	}
	return nil
}

func consumeComponentValue(decoder *json.Decoder, depth int) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	if delim != '{' && delim != '[' {
		return fmt.Errorf("invalid snapshot JSON")
	}
	if depth > 64 {
		return fmt.Errorf("snapshot JSON nesting limit")
	}
	seen := make(map[string]bool)
	for decoder.More() {
		if delim == '{' {
			token, err = decoder.Token()
			if err != nil {
				return err
			}
			name, valid := token.(string)
			if !valid || seen[name] {
				return fmt.Errorf("duplicate snapshot field")
			}
			seen[name] = true
		}
		if err = consumeComponentValue(decoder, depth+1); err != nil {
			return err
		}
	}
	_, err = decoder.Token()
	return err
}

func ValidateComponentDeclaration(d *DOCXAppendixDeclaration) error {
	if d == nil || !utf8.ValidString(d.RegistryYAML) || !validExtractDigest(d.RegistrySHA256) || !validExtractDigest(d.BodyRecipeSHA256) || !validExtractDigest(d.ParserRecipeSHA256) || fmt.Sprintf("%x", sha256.Sum256([]byte(d.RegistryYAML))) != d.RegistrySHA256 {
		return fmt.Errorf("invalid component declaration")
	}
	if _, err := source.ParseDOCXAppendices([]byte(d.RegistryYAML)); err != nil {
		return fmt.Errorf("invalid frozen registry: %w", err)
	}
	return nil
}
