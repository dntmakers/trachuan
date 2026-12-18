//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/exactjson"
)

const RecordVersion = 1

var recordKeys = []string{"version", "id", "stage", "inputs", "outputs"}

type Record struct {
	ID      string
	Stage   string
	Inputs  map[string]Member
	Outputs map[string]Member
	Fields  map[string]json.RawMessage
}

type RootsFunc func(fields map[string]json.RawMessage) (Roots, error)

func EncodeRecord(r Record) ([]byte, error) {
	if !validID(r.ID) || !validStage(r.Stage) {
		return nil, fail(CodeInternal, errors.New("invalid record identity"))
	}
	root := map[string]any{"version": RecordVersion, "id": r.ID, "stage": r.Stage, "inputs": members(r.Inputs), "outputs": members(r.Outputs)}
	for key, value := range r.Fields {
		if slices.Contains(recordKeys, key) {
			return nil, fail(CodeInternal, errors.New("reserved record field"))
		}
		root[key] = value
	}
	raw, err := json.Marshal(root)
	if err != nil {
		return nil, fail(CodeInternal, err)
	}
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil {
		return nil, fail(CodeInternal, err)
	}
	return canonical, nil
}

func DecodeRecord(raw []byte, id, stage string, fields []string, roots RootsFunc) (Record, error) {
	invalid := fail(CodeInputChanged, errors.New("invalid proof record"))
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil || !bytes.Equal(canonical, raw) {
		return Record{}, invalid
	}
	root, err := closedTopObject(raw, append(slices.Clone(recordKeys), fields...)...)
	if err != nil || string(root["version"]) != strconv.Itoa(RecordVersion) {
		return Record{}, invalid
	}
	if gotID, ok := decodeString(root["id"]); !ok || gotID != id || !validID(id) {
		return Record{}, invalid
	}
	if gotStage, ok := decodeString(root["stage"]); !ok || gotStage != stage || !validStage(stage) {
		return Record{}, invalid
	}
	r := Record{ID: id, Stage: stage, Fields: map[string]json.RawMessage{}}
	if r.Inputs, err = decodeMembers(root["inputs"]); err != nil {
		return Record{}, invalid
	}
	if r.Outputs, err = decodeMembers(root["outputs"]); err != nil {
		return Record{}, invalid
	}
	for _, name := range fields {
		r.Fields[name] = root[name]
	}
	allowed, err := roots(r.Fields)
	if err != nil {
		return Record{}, err
	}
	if allowed.ID != id {
		return Record{}, invalid
	}
	return r, r.checkKeys(allowed)
}

func (r Record) checkKeys(allowed Roots) error {
	seen := map[string]bool{}
	if err := allowed.checkKeys(r.Inputs, seen); err != nil {
		return err
	}
	if err := allowed.checkKeys(r.Outputs, seen); err != nil {
		return err
	}
	prefix := stagePrefix(r.ID, r.Stage)
	for key := range r.Inputs {
		if strings.HasPrefix(key, prefix) {
			return fail(CodeUnsafePath, errors.New("stage output recorded as input"))
		}
	}
	for key := range r.Outputs {
		if !strings.HasPrefix(key, prefix) || key == prefix+"manifest.json" {
			return fail(CodeUnsafePath, errors.New("record output outside its stage"))
		}
	}
	return nil
}

func members(m map[string]Member) map[string]Member {
	if m == nil {
		return map[string]Member{}
	}
	return m
}

func decodeMembers(raw json.RawMessage) (map[string]Member, error) {
	if !isObject(raw) {
		return nil, errors.New("invalid members")
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	out := make(map[string]Member, len(entries))
	for key, value := range entries {
		m, err := decodeMember(value)
		if err != nil {
			return nil, err
		}
		out[key] = m
	}
	return out, nil
}

func decodeMember(raw json.RawMessage) (Member, error) {
	fields, err := closedObject(raw, "size", "sha256")
	if err != nil {
		return Member{}, err
	}
	size, ok := decodeCount(fields["size"])
	if !ok {
		return Member{}, errors.New("invalid member size")
	}
	sum, ok := decodeString(fields["sha256"])
	if !ok || !isHex64(sum) {
		return Member{}, errors.New("invalid member digest")
	}
	return Member{Size: size, SHA256: sum}, nil
}

func closedTopObject(raw json.RawMessage, keys ...string) (map[string]json.RawMessage, error) {
	if !isObject(raw) {
		return nil, errors.New("invalid JSON object")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != len(keys) {
		return nil, errors.New("invalid JSON object")
	}
	for _, key := range keys {
		if _, ok := fields[key]; !ok {
			return nil, errors.New("invalid JSON object")
		}
	}
	return fields, nil
}

func closedObject(raw json.RawMessage, keys ...string) (map[string]json.RawMessage, error) {
	if !isObject(raw) {
		return nil, errors.New("invalid JSON object")
	}
	fields, err := exactjson.Object(raw)
	if err != nil || len(fields) != len(keys) {
		return nil, errors.New("invalid JSON object")
	}
	for _, key := range keys {
		if _, ok := fields[key]; !ok {
			return nil, errors.New("invalid JSON object")
		}
	}
	return fields, nil
}

func isObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func decodeString(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", false
	}
	var value string
	return value, json.Unmarshal(trimmed, &value) == nil
}

func decodeCount(raw json.RawMessage) (int64, bool) {
	token := string(bytes.TrimSpace(raw))
	if token == "" || (len(token) > 1 && token[0] == '0') {
		return 0, false
	}
	for _, c := range token {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	value, err := strconv.ParseInt(token, 10, 64)
	return value, err == nil
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
