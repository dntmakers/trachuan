package docx

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

func identityJSON(anchor, fileSHA256, text string) []byte {
	var b strings.Builder
	b.WriteString(`{"anchor":`)
	appendJSONString(&b, anchor)
	b.WriteString(`,"file_sha256":`)
	appendJSONString(&b, fileSHA256)
	b.WriteString(`,"text":`)
	appendJSONString(&b, text)
	b.WriteByte('}')
	return []byte(b.String())
}

func appendJSONString(b *strings.Builder, s string) {
	const digits = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte(digits[byte(r)>>4])
			b.WriteByte(digits[byte(r)&15])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

func nodeID(anchor, fileSHA256, text string) string {
	sum := sha256.Sum256(identityJSON(anchor, fileSHA256, text))
	return "tx:" + hex.EncodeToString(sum[:])
}
