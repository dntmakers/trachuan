package corpuscompat

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
)

//go:embed law.json
var lawJSON []byte

type LawVersion struct {
	Schema             int
	ProjectionVersions []int
	WriteProjection    *int
	KnowledgeRules     string
}

func ParseLaw(data []byte) ([]LawVersion, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := readValue(dec)
	if err != nil {
		return nil, fmt.Errorf("read law map: %w", err)
	}
	if _, err = dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("law map has trailing data")
	}
	root, ok := value.(map[string]any)
	if !ok || len(root) != 2 {
		return nil, fmt.Errorf("invalid law map header")
	}
	version, ok := integer(root["version"])
	if !ok || version != 1 {
		return nil, fmt.Errorf("invalid law map version")
	}
	items, ok := root["law"].([]any)
	if !ok || len(items) != 8 {
		return nil, fmt.Errorf("invalid law map rows")
	}
	rows := make([]LawVersion, 0, len(items))
	for i, item := range items {
		obj, ok := item.(map[string]any)
		if !ok || len(obj) != 4 {
			return nil, fmt.Errorf("invalid law row %d", i)
		}
		schema, ok := integer(obj["schema"])
		if !ok || schema != i+4 {
			return nil, fmt.Errorf("invalid schema at row %d", i)
		}
		rules, ok := obj["knowledge_rules"].(string)
		if !ok || (rules != "knowledge/1" && rules != "knowledge/2") {
			return nil, fmt.Errorf("invalid knowledge rules for schema %d", schema)
		}
		versions, ok := obj["projection_versions"].([]any)
		if !ok {
			return nil, fmt.Errorf("invalid projection list for schema %d", schema)
		}
		row := LawVersion{Schema: schema, KnowledgeRules: rules, ProjectionVersions: make([]int, 0, len(versions))}
		for _, value := range versions {
			version, valid := integer(value)
			if !valid || (version != 2 && version != 3) || (len(row.ProjectionVersions) > 0 && version <= row.ProjectionVersions[len(row.ProjectionVersions)-1]) {
				return nil, fmt.Errorf("invalid projection version for schema %d", schema)
			}
			row.ProjectionVersions = append(row.ProjectionVersions, version)
		}
		writer, present := obj["write_projection"]
		if !present {
			return nil, fmt.Errorf("missing writer for schema %d", schema)
		}
		if writer != nil {
			version, valid := integer(writer)
			if !valid {
				return nil, fmt.Errorf("invalid writer for schema %d", schema)
			}
			found := false
			for _, accepted := range row.ProjectionVersions {
				found = found || version == accepted
			}
			if !found {
				return nil, fmt.Errorf("writer not accepted for schema %d", schema)
			}
			row.WriteProjection = &version
		} else if len(row.ProjectionVersions) != 0 {
			return nil, fmt.Errorf("missing writer for schema %d", schema)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func LookupLaw(schema int) (LawVersion, error) {
	rows, err := ParseLaw(lawJSON)
	if err != nil {
		return LawVersion{}, err
	}
	for _, row := range rows {
		if row.Schema == schema {
			return row, nil
		}
	}
	return LawVersion{}, fmt.Errorf("unsupported law schema %d", schema)
}

func integer(value any) (int, bool) {
	n, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := strconv.Atoi(string(n))
	return i, err == nil
}

func readValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delim {
	case '{':
		obj := make(map[string]any)
		for dec.More() {
			keyToken, keyErr := dec.Token()
			if keyErr != nil {
				return nil, keyErr
			}
			key, valid := keyToken.(string)
			if !valid {
				return nil, fmt.Errorf("invalid object key")
			}
			if _, exists := obj[key]; exists {
				return nil, fmt.Errorf("duplicate key %q", key)
			}
			obj[key], err = readValue(dec)
			if err != nil {
				return nil, err
			}
		}
		_, err = dec.Token()
		return obj, err
	case '[':
		values := make([]any, 0)
		for dec.More() {
			value, valueErr := readValue(dec)
			if valueErr != nil {
				return nil, valueErr
			}
			values = append(values, value)
		}
		_, err = dec.Token()
		return values, err
	default:
		return nil, fmt.Errorf("unexpected delimiter %q", delim)
	}
}
