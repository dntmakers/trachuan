package embedding

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"

	"danny.vn/trachuan/internal/exactjson"
)

type registryDocument struct {
	Version     int             `json:"version"`
	Revision    int64           `json:"revision"`
	ServicePair string          `json:"service_pair"`
	WriterPair  string          `json:"writer_pair"`
	Pairs       []registryPair  `json:"pairs"`
	Classes     []registryClass `json:"classes"`
}

type registryPair struct {
	ID           string `json:"id"`
	DocumentHash string `json:"document_hash"`
	QueryHash    string `json:"query_hash"`
}

type registryClass struct {
	Reference     string           `json:"reference"`
	FixtureSHA256 string           `json:"fixture_sha256"`
	Members       []registryMember `json:"members"`
}

type registryMember struct {
	Pair   string          `json:"pair"`
	Proofs []registryProof `json:"proofs"`
}

type registryProof struct {
	Side     string `json:"side"`
	Platform string `json:"platform"`
	SHA256   string `json:"sha256"`
}

var (
	pairIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func decodeRegistry(raw []byte) (registryDocument, error) {
	var document registryDocument
	if err := decodeClosed(raw, &document); err != nil {
		return registryDocument{}, err
	}
	if document.Version != 1 {
		return registryDocument{}, fmt.Errorf("unknown version %d", document.Version)
	}
	if document.Revision < 1 {
		return registryDocument{}, fmt.Errorf("revision %d is not positive", document.Revision)
	}
	if len(document.Pairs) == 0 {
		return registryDocument{}, errors.New("no pairs")
	}
	return document, nil
}

func decodeClosed(raw []byte, target any) error {
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil {
		return fmt.Errorf("strict JSON: %w", err)
	}
	if err = checkClosed(canonical, reflect.TypeOf(target).Elem()); err != nil {
		return fmt.Errorf("closed schema: %w", err)
	}
	if err = json.Unmarshal(canonical, target); err != nil {
		return fmt.Errorf("closed schema: %w", err)
	}
	return nil
}

func checkClosed(raw json.RawMessage, schema reflect.Type) error {
	if string(raw) == "null" {
		return errors.New("null value")
	}
	switch schema.Kind() {
	case reflect.Struct:
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
		if len(fields) != schema.NumField() {
			return fmt.Errorf("%d fields, want %d", len(fields), schema.NumField())
		}
		for field := range schema.Fields() {
			name := field.Tag.Get("json")
			value, ok := fields[name]
			if !ok {
				return fmt.Errorf("missing field %s", name)
			}
			if err := checkClosed(value, field.Type); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	case reflect.Slice:
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return err
		}
		for i, item := range items {
			if err := checkClosed(item, schema.Elem()); err != nil {
				return fmt.Errorf("item %d: %w", i, err)
			}
		}
	}
	return nil
}
