package releasechange

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"danny.vn/trachuan/internal/releasechanges"
)

func observationJSONBounds(data []byte) error {
	if len(data) > 16*1024*1024 {
		return fmt.Errorf("observation input exceeds size limit")
	}
	depth := 0
	quoted, escaped := false, false
	for _, b := range data {
		if quoted {
			if escaped {
				escaped = false
			} else if b == '\\' {
				escaped = true
			} else if b == '"' {
				quoted = false
			}
			continue
		}
		switch b {
		case '"':
			quoted = true
		case '[', '{':
			depth++
			if depth > 64 {
				return fmt.Errorf("observation nesting limit")
			}
		case ']', '}':
			depth--
		}
	}
	return nil
}

func observationValues(data []byte) (any, error) {
	if err := PreflightOptInProofJSON(data); err != nil {
		return nil, err
	}
	wrapped := append([]byte(`{"value":`), data...)
	wrapped = append(wrapped, '}')
	if _, err := releasechanges.CanonicalPayload(wrapped); err != nil {
		return nil, fmt.Errorf("invalid observation JSON: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("trailing observation JSON")
	}
	return observationNumbers(value, 0)
}

func observationNumbers(value any, depth int) (any, error) {
	if depth > 64 {
		return nil, fmt.Errorf("observation nesting limit")
	}
	switch v := value.(type) {
	case nil, bool, string:
		return v, nil
	case json.Number:
		parsed, err := strconv.ParseInt(string(v), 10, 64)
		if err != nil || strconv.FormatInt(parsed, 10) != string(v) {
			return nil, fmt.Errorf("invalid observation integer")
		}
		return parsed, nil
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			converted, err := observationNumbers(item, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = converted
		}
		return out, nil
	default:
		return nil, fmt.Errorf("invalid observation value")
	}
}

func observationHashValue(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func KnowledgeStaleHashes(entryData, stateData []byte, row []string) (string, string, error) {
	entry, stateValue, err := validatedObservation(entryData, stateData)
	if err != nil {
		return "", "", err
	}
	if len(row) != 4 {
		return "", "", fmt.Errorf("invalid gap row")
	}
	for _, field := range row {
		if !utf8.ValidString(field) || strings.ContainsRune(field, 0) {
			return "", "", fmt.Errorf("invalid gap field")
		}
	}
	reasons := []string{"document_absent", "baseline", "incomplete", "anchor_absent", "ambiguous", "contract", "number_norm", "text_source", "text", "heading", "ancestors"}
	if row[0] != "build" || row[1] != entry[2] || row[2] != "knowledge_stale" || !strings.HasPrefix(row[3], entry[0].(string)+":") || !slices.Contains(reasons, strings.TrimPrefix(row[3], entry[0].(string)+":")) {
		return "", "", fmt.Errorf("gap row differs from entry")
	}
	reason := replayStaleReason(entry, stateValue)
	if reason == "" || row[3] != entry[0].(string)+":"+reason {
		return "", "", fmt.Errorf("stale reason differs from observation")
	}
	key, err := observationHashValue([]any{row[2], "stage_item", row[:2], row[3]})
	if err != nil {
		return "", "", err
	}
	fingerprint, err := observationHashValue([]any{row[0], row[1], row[2], row[3], entry, stateValue})
	return key, fingerprint, err
}
