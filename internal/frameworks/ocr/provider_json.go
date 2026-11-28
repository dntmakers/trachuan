package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode"
)

type providerKind uint8

const (
	visionProvider providerKind = iota + 1
	checkerProvider
	countProvider
)

const (
	visionMaxNodes  = 1_000_000
	visionMaxDepth  = 32
	checkerMaxNodes = 100_000
	checkerMaxDepth = 16
	countMaxNodes   = 4_096
	countMaxDepth   = 16
)

type providerBudget struct{ maxNodes, maxDepth, used int }

type providerValue struct {
	kind      byte
	scalar    any
	object    map[string]*providerValue
	folded    map[string]string
	ambiguous map[string]bool
	array     []*providerValue
	valid     bool
}

func foldProviderKey(key string) string {
	var out strings.Builder
	for _, r := range key {
		lowest := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			if next < lowest {
				lowest = next
			}
		}
		out.WriteRune(lowest)
	}
	return out.String()
}

func providerTokenStart(data []byte, offset int64) int {
	i := int(offset)
	for i < len(data) {
		switch data[i] {
		case ' ', '\n', '\r', '\t', ',', ':':
			i++
		default:
			return i
		}
	}
	return i
}

func parseProviderValue(dec *json.Decoder, data []byte, depth int, budget *providerBudget) (*providerValue, error) {
	if budget.used >= budget.maxNodes {
		return nil, errors.New("provider JSON node limit exceeded")
	}
	budget.used++
	start := providerTokenStart(data, dec.InputOffset())
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := token.(json.Delim)
	if isDelim && (delim == '{' || delim == '[') && depth >= budget.maxDepth {
		return nil, errors.New("provider JSON nesting exceeds limit")
	}
	value := &providerValue{valid: true}
	if !isDelim {
		value.kind = 'v'
		value.scalar = token
		value.valid = validJSONUnicode(data[start:int(dec.InputOffset())])
		return value, nil
	}
	switch delim {
	case '{':
		value.kind = 'o'
		value.object = map[string]*providerValue{}
		value.folded = map[string]string{}
		value.ambiguous = map[string]bool{}
		for dec.More() {
			keyStart := providerTokenStart(data, dec.InputOffset())
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("invalid provider key")
			}
			keyValid := validJSONUnicode(data[keyStart:int(dec.InputOffset())])
			child, err := parseProviderValue(dec, data, depth+1, budget)
			if err != nil {
				return nil, err
			}
			folded := foldProviderKey(key)
			if _, exists := value.folded[folded]; exists {
				value.ambiguous[folded] = true
				value.valid = false
			} else {
				value.folded[folded] = key
				value.object[key] = child
			}
			if !keyValid || !child.valid {
				value.valid = false
			}
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim('}') {
			return nil, errors.New("invalid provider object")
		}
	case '[':
		value.kind = 'a'
		value.array = []*providerValue{}
		for dec.More() {
			child, err := parseProviderValue(dec, data, depth+1, budget)
			if err != nil {
				return nil, err
			}
			value.array = append(value.array, child)
			if !child.valid {
				value.valid = false
			}
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim(']') {
			return nil, errors.New("invalid provider array")
		}
	default:
		return nil, errors.New("invalid provider JSON")
	}
	return value, nil
}

func parseProviderJSON(data []byte, kind providerKind) (*providerValue, error) {
	var budget providerBudget
	switch kind {
	case visionProvider:
		budget = providerBudget{maxNodes: visionMaxNodes, maxDepth: visionMaxDepth}
	case checkerProvider:
		budget = providerBudget{maxNodes: checkerMaxNodes, maxDepth: checkerMaxDepth}
	case countProvider:
		budget = providerBudget{maxNodes: countMaxNodes, maxDepth: countMaxDepth}
	default:
		return nil, errors.New("invalid provider response kind")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := parseProviderValue(dec, data, 0, &budget)
	if err != nil {
		return nil, errors.New("invalid provider JSON")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("invalid provider JSON")
	}
	return value, nil
}

func (v *providerValue) field(name string) (*providerValue, error) {
	if v == nil || v.kind != 'o' {
		return nil, errors.New("invalid provider object")
	}
	folded := foldProviderKey(name)
	if v.ambiguous[folded] {
		return nil, errors.New("ambiguous provider field")
	}
	actual, ok := v.folded[folded]
	if !ok {
		return nil, nil
	}
	if actual != name {
		return nil, errors.New("invalid provider field name")
	}
	return v.object[actual], nil
}

func (v *providerValue) text() (string, error) {
	if v == nil || v.kind != 'v' {
		return "", errors.New("invalid provider string")
	}
	text, ok := v.scalar.(string)
	if !ok {
		return "", errors.New("invalid provider string")
	}
	return text, nil
}

func (v *providerValue) integer() (int64, error) {
	if v == nil || v.kind != 'v' {
		return 0, errors.New("invalid provider integer")
	}
	number, ok := v.scalar.(json.Number)
	if !ok {
		return 0, errors.New("invalid provider integer")
	}
	result, err := strconv.ParseInt(string(number), 10, 64)
	if err != nil {
		return 0, errors.New("invalid provider integer")
	}
	return result, nil
}

func (v *providerValue) isNull() bool { return v != nil && v.kind == 'v' && v.scalar == nil }
