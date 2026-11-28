package releaseverify

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

func canonical(value any) ([]byte, error) {
	var out bytes.Buffer
	err := appendCanonical(&out, value)
	return out.Bytes(), err
}
func appendCanonical(out *bytes.Buffer, v any) error {
	switch x := v.(type) {
	case nil:
		out.WriteString("null")
	case bool:
		out.WriteString(strconv.FormatBool(x))
	case string:
		if !utf8.ValidString(x) {
			return errors.New("invalid string")
		}
		out.WriteByte('"')
		for _, r := range x {
			switch r {
			case '"', '\\':
				out.WriteByte('\\')
				out.WriteRune(r)
			case '\b':
				out.WriteString(`\b`)
			case '\f':
				out.WriteString(`\f`)
			case '\n':
				out.WriteString(`\n`)
			case '\r':
				out.WriteString(`\r`)
			case '\t':
				out.WriteString(`\t`)
			default:
				if r < 0x20 {
					out.WriteString(`\u00`)
					out.WriteString("0123456789abcdef"[r>>4 : r>>4+1])
					out.WriteString("0123456789abcdef"[r&15 : r&15+1])
				} else {
					out.WriteRune(r)
				}
			}
		}
		out.WriteByte('"')
	case json.Number:
		s := string(x)
		if !strings.ContainsAny(s, ".eE") {
			if s == "-0" {
				s = "0"
			}
			out.WriteString(s)
			break
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return errors.New("invalid number")
		}
		scientific := strconv.FormatFloat(f, 'e', -1, 64)
		index := strings.LastIndexByte(scientific, 'e')
		exponent, err := strconv.Atoi(scientific[index+1:])
		if err != nil {
			return errors.New("invalid number")
		}
		if exponent < -4 || exponent >= 16 {
			out.WriteString(scientific)
		} else {
			decimal := strconv.FormatFloat(f, 'f', -1, 64)
			if !strings.Contains(decimal, ".") {
				decimal += ".0"
			}
			out.WriteString(decimal)
		}
	case []any:
		out.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := appendCanonical(out, item); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				out.WriteByte(',')
			}
			if err := appendCanonical(out, k); err != nil {
				return err
			}
			out.WriteByte(':')
			if err := appendCanonical(out, x[k]); err != nil {
				return err
			}
		}
		out.WriteByte('}')
	default:
		return errors.New("invalid JSON value")
	}
	return nil
}
