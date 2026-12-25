package releasecheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"unicode/utf8"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/exactjson"
)

const queryDescriptionLimit = 64 << 10

func DescribeSupportedQuery(ctx context.Context, input io.Reader, authSchemaVersion int64) (SupportedReport, error) {
	if authSchemaVersion <= 0 {
		return SupportedReport{}, errors.New("invalid auth schema version")
	}
	raw, err := readQueryDescription(ctx, input)
	if err != nil {
		return SupportedReport{}, err
	}
	running, err := decodeQueryDescription(raw)
	if err != nil {
		return SupportedReport{}, err
	}
	report, err := supportedReport(running)
	if err != nil {
		return SupportedReport{}, err
	}
	report.AuthSchemaVersion = &authSchemaVersion
	return report, nil
}

func readQueryDescription(ctx context.Context, input io.Reader) ([]byte, error) {
	type result struct {
		raw []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		raw, err := io.ReadAll(io.LimitReader(input, queryDescriptionLimit+1))
		done <- result{raw, err}
	}()
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("read query recipe description: %w", ctx.Err())
	case read := <-done:
		if read.err != nil {
			return nil, errors.New("read query recipe description failed")
		}
		return read.raw, nil
	}
}

func decodeQueryDescription(raw []byte) (embedding.Report, error) {
	invalid := errors.New("invalid query recipe description")
	if len(raw) > queryDescriptionLimit || !utf8.Valid(raw) {
		return embedding.Report{}, invalid
	}
	description, err := decodeClosed(raw, []string{"recipe", "sha256"})
	if err != nil {
		return embedding.Report{}, invalid
	}
	recipeFields, err := jsonFields(embedding.Recipe{})
	if err != nil {
		return embedding.Report{}, invalid
	}
	var recipe embedding.Recipe
	var hash string
	if _, err = decodeClosed(description["recipe"], recipeFields); err != nil || json.Unmarshal(description["recipe"], &recipe) != nil || !exactjson.MatchesJSON(description["recipe"], recipe) || json.Unmarshal(description["sha256"], &hash) != nil {
		return embedding.Report{}, invalid
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(hash) || hash != recipe.Hash() {
		return embedding.Report{}, invalid
	}
	return embedding.Report{ProtocolVersion: 1, RecipeHash: hash, Recipe: recipe}, nil
}

func jsonFields(value any) ([]string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	return names, nil
}

func decodeClosed(raw []byte, fields []string) (map[string]json.RawMessage, error) {
	invalid := errors.New("invalid closed JSON object")
	want := make(map[string]bool, len(fields))
	for _, field := range fields {
		want[field] = true
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if open, err := decoder.Token(); err != nil || open != json.Delim('{') {
		return nil, invalid
	}
	values := make(map[string]json.RawMessage, len(fields))
	for decoder.More() {
		token, err := decoder.Token()
		key, isKey := token.(string)
		if err != nil || !isKey || !want[key] || values[key] != nil {
			return nil, invalid
		}
		var value json.RawMessage
		if err = decoder.Decode(&value); err != nil || string(value) == "null" {
			return nil, invalid
		}
		values[key] = value
	}
	if closing, err := decoder.Token(); err != nil || closing != json.Delim('}') {
		return nil, invalid
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) || len(values) != len(want) {
		return nil, invalid
	}
	return values, nil
}
