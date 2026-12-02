package downstream

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
)

func readBoundedLine(br *bufio.Reader, maxBytes int) ([]byte, error) {
	var line []byte
	for {
		frag, err := br.ReadSlice('\n')
		if len(line)+len(frag) > maxBytes {
			return nil, fmt.Errorf("line exceeds %d bytes", maxBytes)
		}
		line = append(line, frag...)
		if err == nil {
			return line, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(line) == 0 {
				return nil, io.EOF
			}
			return nil, fmt.Errorf("missing trailing LF")
		}
		return nil, fmt.Errorf("read line: %w", err)
	}
}

func scanBoundedLines(r io.Reader, fn func(lineNum int, line []byte) error) error {
	br := bufio.NewReaderSize(r, 64*1024)
	total := 0
	lineNum := 0
	for {
		raw, err := readBoundedLine(br, MaxLineBytes)
		if errors.Is(err, io.EOF) && len(raw) == 0 {
			break
		}
		if err != nil {
			return err
		}
		total += len(raw)
		if total > MaxFileBytes {
			return fmt.Errorf("file exceeds %d bytes", MaxFileBytes)
		}
		lineNum++
		if err := fn(lineNum, raw[:len(raw)-1]); err != nil {
			return fmt.Errorf("line %d: %w", lineNum, err)
		}
	}
	if lineNum == 0 {
		return fmt.Errorf("missing header")
	}
	return nil
}

func decodeObject(raw []byte) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || raw[0] != '{' {
		return nil, fmt.Errorf("expected JSON object")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("decode object: %w", err)
	}
	return obj, nil
}

func checkExactKeys(obj map[string]json.RawMessage, required []string, optional []string) error {
	for _, key := range required {
		if _, ok := obj[key]; !ok {
			return fmt.Errorf("missing required field %q", key)
		}
	}
	for key := range obj {
		if !slices.Contains(required, key) && !slices.Contains(optional, key) {
			return fmt.Errorf("unknown field %q", key)
		}
	}
	return nil
}

func decodeString(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || raw[0] != '"' {
		return "", fmt.Errorf("expected string")
	}
	var out string
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("decode string: %w", err)
	}
	return out, nil
}

func decodeNullableString(raw json.RawMessage) (*string, error) {
	if string(raw) == "null" {
		return nil, nil
	}
	s, err := decodeString(raw)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func decodeBool(raw json.RawMessage) (bool, error) {
	switch string(raw) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("expected boolean")
	}
}

func decodeInt(raw json.RawMessage) (int, error) {
	if len(raw) == 0 || raw[0] == '"' || string(raw) == "null" {
		return 0, fmt.Errorf("expected integer")
	}
	v, err := strconv.Atoi(string(raw))
	if err != nil {
		return 0, fmt.Errorf("decode integer: %w", err)
	}
	return v, nil
}

func decodeStringSlice(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || raw[0] != '[' {
		return nil, fmt.Errorf("expected array")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("decode array: %w", err)
	}
	out := make([]string, len(items))
	for i, item := range items {
		s, err := decodeString(item)
		if err != nil {
			return nil, fmt.Errorf("array element %d: %w", i, err)
		}
		out[i] = s
	}
	return out, nil
}

func decodeStringMap(raw json.RawMessage) (map[string]string, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(obj))
	for k, v := range obj {
		s, err := decodeString(v)
		if err != nil {
			return nil, fmt.Errorf("map value %q: %w", k, err)
		}
		out[k] = s
	}
	return out, nil
}

func decodeVersionKey(raw json.RawMessage) (VersionKey, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return VersionKey{}, err
	}
	if err = checkExactKeys(obj, []string{"code", "version"}, nil); err != nil {
		return VersionKey{}, err
	}
	code, err := decodeString(obj["code"])
	if err != nil {
		return VersionKey{}, err
	}
	version, err := decodeString(obj["version"])
	if err != nil {
		return VersionKey{}, err
	}
	return VersionKey{Code: code, Version: version}, nil
}

func decodeNullableVersionKey(raw json.RawMessage) (*VersionKey, error) {
	if string(raw) == "null" {
		return nil, nil
	}
	k, err := decodeVersionKey(raw)
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func decodeControlKey(raw json.RawMessage) (ControlKey, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return ControlKey{}, err
	}
	if err = checkExactKeys(obj, []string{"code", "version", "citation"}, nil); err != nil {
		return ControlKey{}, err
	}
	code, err := decodeString(obj["code"])
	if err != nil {
		return ControlKey{}, err
	}
	version, err := decodeString(obj["version"])
	if err != nil {
		return ControlKey{}, err
	}
	citation, err := decodeString(obj["citation"])
	if err != nil {
		return ControlKey{}, err
	}
	return ControlKey{Code: code, Version: version, Citation: citation}, nil
}

func decodeNullableControlKey(raw json.RawMessage) (*ControlKey, error) {
	if string(raw) == "null" {
		return nil, nil
	}
	k, err := decodeControlKey(raw)
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func decodeLawKey(raw json.RawMessage) (LawKey, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return LawKey{}, err
	}
	if err = checkExactKeys(obj, []string{"country", "key", "anchor"}, nil); err != nil {
		return LawKey{}, err
	}
	country, err := decodeString(obj["country"])
	if err != nil {
		return LawKey{}, err
	}
	key, err := decodeString(obj["key"])
	if err != nil {
		return LawKey{}, err
	}
	anchor, err := decodeString(obj["anchor"])
	if err != nil {
		return LawKey{}, err
	}
	return LawKey{Country: country, Key: key, Anchor: anchor}, nil
}

func decodeEdgeTarget(edgeKind string, raw json.RawMessage) (EdgeTarget, error) {
	switch edgeKind {
	case EdgeWithinVersion, EdgeCrossVersion:
		k, err := decodeControlKey(raw)
		if err != nil {
			return EdgeTarget{}, err
		}
		return EdgeTarget{Control: &k}, nil
	case EdgeControlLaw:
		k, err := decodeLawKey(raw)
		if err != nil {
			return EdgeTarget{}, err
		}
		return EdgeTarget{Law: &k}, nil
	default:
		return EdgeTarget{}, fmt.Errorf("unknown edge_kind %q", edgeKind)
	}
}
