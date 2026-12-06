package extract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type componentJSONEncoder struct {
	data      []byte
	limit     int64
	used      int64
	countOnly bool
	canonical bool
}

type componentJSONField struct {
	name  string
	value reflect.Value
}

func boundedComponentJSON(value any, limit int64, canonical bool) ([]byte, error) {
	if limit < 0 {
		return nil, fmt.Errorf("invalid component member limit")
	}
	e := componentJSONEncoder{limit: limit, canonical: canonical}
	if err := e.value(reflect.ValueOf(value)); err != nil {
		return nil, err
	}
	return e.data, nil
}

func componentJSONSize(value any, limit int64) (int64, error) {
	if limit < 0 {
		return 0, fmt.Errorf("invalid component member limit")
	}
	e := componentJSONEncoder{limit: limit, countOnly: true}
	if err := e.value(reflect.ValueOf(value)); err != nil {
		return 0, err
	}
	return e.used, nil
}

func (e *componentJSONEncoder) write(data []byte) error {
	if int64(len(data)) > e.limit-e.used {
		return fmt.Errorf("component member exceeds limit")
	}
	e.used += int64(len(data))
	if e.countOnly {
		return nil
	}
	if len(data) > math.MaxInt-len(e.data) {
		return fmt.Errorf("component member size overflow")
	}
	need := len(e.data) + len(data)
	if need > cap(e.data) {
		next := math.MaxInt
		if cap(e.data) <= math.MaxInt/2 {
			next = cap(e.data) * 2
		}
		if next < 64 {
			next = 64
		}
		if next < need {
			next = need
		}
		if int64(next) > e.limit {
			next = int(e.limit)
		}
		buffer := make([]byte, len(e.data), next)
		copy(buffer, e.data)
		e.data = buffer
	}
	e.data = append(e.data, data...)
	return nil
}

func (e *componentJSONEncoder) text(value string) error { return e.write([]byte(value)) }

func (e *componentJSONEncoder) value(v reflect.Value) error {
	if !v.IsValid() {
		return e.text("null")
	}
	for v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return e.text("null")
		}
		v = v.Elem()
	}
	if v.Type() == reflect.TypeFor[json.RawMessage]() {
		return e.raw(v.Bytes())
	}
	if v.Type() == reflect.TypeFor[json.Number]() {
		value := v.String()
		if len(value) == 0 || (value[0] != '-' && (value[0] < '0' || value[0] > '9')) || !json.Valid([]byte(value)) || strings.ContainsAny(value, ".eE") {
			return fmt.Errorf("invalid component integer")
		}
		if e.canonical && value == "-0" {
			value = "0"
		}
		return e.text(value)
	}
	switch v.Kind() {
	case reflect.String:
		return e.string(v.String())
	case reflect.Bool:
		if v.Bool() {
			return e.text("true")
		}
		return e.text("false")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return e.text(strconv.FormatInt(v.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return e.text(strconv.FormatUint(v.Uint(), 10))
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			return e.text("null")
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return fmt.Errorf("unsupported component byte array")
		}
		if err := e.text("["); err != nil {
			return err
		}
		for i := 0; i < v.Len(); i++ {
			if i > 0 {
				if err := e.text(","); err != nil {
					return err
				}
			}
			if err := e.value(v.Index(i)); err != nil {
				return err
			}
		}
		return e.text("]")
	case reflect.Map:
		if v.IsNil() {
			return e.text("null")
		}
		if v.Type().Key().Kind() != reflect.String {
			return fmt.Errorf("invalid component object key")
		}
		keys := v.MapKeys()
		fields := make([]componentJSONField, 0, len(keys))
		for _, key := range keys {
			name := key.String()
			if e.canonical && !utf8.ValidString(name) {
				counter := componentJSONEncoder{limit: e.limit - e.used, countOnly: true, canonical: true}
				if err := counter.string(name); err != nil {
					return err
				}
				name = string([]rune(name))
			}
			fields = append(fields, componentJSONField{name: name, value: v.MapIndex(key)})
		}
		sort.Slice(fields, func(i, j int) bool { return fields[i].name < fields[j].name })
		if e.canonical {
			for i := 1; i < len(fields); i++ {
				if fields[i-1].name == fields[i].name {
					return fmt.Errorf("duplicate canonical object key")
				}
			}
		}
		return e.object(fields)
	case reflect.Struct:
		fields, err := componentJSONFields(v)
		if err != nil {
			return err
		}
		if e.canonical {
			sort.Slice(fields, func(i, j int) bool { return fields[i].name < fields[j].name })
		}
		return e.object(fields)
	default:
		return fmt.Errorf("unsupported component JSON type %s", v.Type())
	}
}

func (e *componentJSONEncoder) object(fields []componentJSONField) error {
	if err := e.text("{"); err != nil {
		return err
	}
	for i, field := range fields {
		if i > 0 {
			if err := e.text(","); err != nil {
				return err
			}
		}
		if err := e.string(field.name); err != nil {
			return err
		}
		if err := e.text(":"); err != nil {
			return err
		}
		if err := e.value(field.value); err != nil {
			return err
		}
	}
	return e.text("}")
}

func componentJSONFields(v reflect.Value) ([]componentJSONField, error) {
	var fields []componentJSONField
	for i := 0; i < v.NumField(); i++ {
		f := v.Type().Field(i)
		if f.PkgPath != "" && !f.Anonymous {
			continue
		}
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		value := v.Field(i)
		if strings.Contains(","+options+",", ",omitempty,") && componentJSONEmpty(value) {
			continue
		}
		if f.Anonymous && name == "" {
			if value.Kind() == reflect.Pointer {
				if value.IsNil() {
					continue
				}
				value = value.Elem()
			}
			if value.Kind() != reflect.Struct {
				return nil, fmt.Errorf("unsupported embedded component field")
			}
			nested, err := componentJSONFields(value)
			if err != nil {
				return nil, err
			}
			fields = append(fields, nested...)
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields = append(fields, componentJSONField{name: name, value: value})
	}
	seen := make(map[string]bool, len(fields))
	for _, field := range fields {
		if seen[field.name] {
			return nil, fmt.Errorf("duplicate component JSON field")
		}
		seen[field.name] = true
	}
	return fields, nil
}

func componentJSONEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Interface, reflect.Pointer:
		return v.IsZero()
	}
	return false
}

func (e *componentJSONEncoder) string(value string) error {
	if err := e.text(`"`); err != nil {
		return err
	}
	for len(value) > 0 {
		r, n := utf8.DecodeRuneInString(value)
		value = value[n:]
		var out string
		switch {
		case r == '"':
			out = `\"`
		case r == '\\':
			out = `\\`
		case r < 0x20:
			if !e.canonical {
				switch r {
				case '\b':
					out = `\b`
				case '\f':
					out = `\f`
				case '\n':
					out = `\n`
				case '\r':
					out = `\r`
				case '\t':
					out = `\t`
				}
			}
			if out == "" {
				out = fmt.Sprintf(`\u%04x`, r)
			}
		case r == utf8.RuneError && n == 1:
			out = "�"
		case !e.canonical && (r == '<' || r == '>' || r == '&' || r == ' ' || r == ' '):
			out = fmt.Sprintf(`\u%04x`, r)
		default:
			out = string(r)
		}
		if err := e.text(out); err != nil {
			return err
		}
	}
	return e.text(`"`)
}

func (e *componentJSONEncoder) raw(data []byte) error {
	if data == nil {
		return e.text("null")
	}
	if e.canonical || !json.Valid(data) || !utf8.Valid(data) {
		return fmt.Errorf("invalid component raw JSON")
	}
	quoted, escaped := false, false
	for i := 0; i < len(data); {
		c := data[i]
		if !quoted && (c == ' ' || c == '\n' || c == '\r' || c == '\t') {
			i++
			continue
		}
		if quoted && !escaped && (c == '<' || c == '>' || c == '&') {
			if err := e.text(fmt.Sprintf(`\u%04x`, c)); err != nil {
				return err
			}
			i++
			continue
		}
		if quoted && i+3 <= len(data) && (bytes.Equal(data[i:i+3], []byte(" ")) || bytes.Equal(data[i:i+3], []byte(" "))) {
			value := string([]byte{92, 'u', '2', '0', '2', '8'})
			if data[i+2] == 0xa9 {
				value = string([]byte{92, 'u', '2', '0', '2', '9'})
			}
			if err := e.text(value); err != nil {
				return err
			}
			i += 3
			escaped = false
			continue
		}
		if err := e.write(data[i : i+1]); err != nil {
			return err
		}
		if quoted {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
		} else if c == '"' {
			quoted = true
		}
		i++
	}
	return nil
}
