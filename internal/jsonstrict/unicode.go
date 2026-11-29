package jsonstrict

import "unicode/utf8"

func unicodeHex4(data []byte) (uint16, bool) {
	if len(data) != 4 {
		return 0, false
	}
	var value uint16
	for _, ch := range data {
		value <<= 4
		switch {
		case ch >= '0' && ch <= '9':
			value += uint16(ch - '0')
		case ch >= 'a' && ch <= 'f':
			value += uint16(ch - 'a' + 10)
		case ch >= 'A' && ch <= 'F':
			value += uint16(ch - 'A' + 10)
		default:
			return 0, false
		}
	}
	return value, true
}
func ValidUnicode(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	inString := false
	for i := 0; i < len(data); i++ {
		if !inString {
			if data[i] == '"' {
				inString = true
			}
			continue
		}
		if data[i] == '"' {
			inString = false
			continue
		}
		if data[i] != '\\' {
			continue
		}
		i++
		if i >= len(data) {
			return false
		}
		if data[i] != 'u' {
			continue
		}
		if i+4 >= len(data) {
			return false
		}
		value, ok := unicodeHex4(data[i+1 : i+5])
		if !ok {
			return false
		}
		i += 4
		if value >= 0xdc00 && value <= 0xdfff {
			return false
		}
		if value >= 0xd800 && value <= 0xdbff {
			if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
				return false
			}
			low, ok := unicodeHex4(data[i+3 : i+7])
			if !ok || low < 0xdc00 || low > 0xdfff {
				return false
			}
			i += 6
		}
	}
	return !inString
}

func ValidString(value string) bool { return utf8.ValidString(value) }
