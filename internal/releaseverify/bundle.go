package releaseverify

import (
	"bytes"
	"encoding/json"
	"io"
	"unicode/utf8"
)

func currentBundle(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	value, err := readValue(d)
	if err != nil {
		return false
	}
	if _, err = d.Token(); err != io.EOF {
		return false
	}
	obj, ok := fields(value, "mediaType messageSignature verificationMaterial", "")
	if !ok || obj["mediaType"] != "application/vnd.dev.sigstore.bundle.v0.3+json" {
		return false
	}
	material, ok := fields(obj["verificationMaterial"], "certificate tlogEntries", "timestampVerificationData")
	if !ok {
		return false
	}
	if _, ok = material["certificate"].(map[string]any); !ok {
		return false
	}
	if value, exists := material["timestampVerificationData"]; exists {
		if _, ok = value.(map[string]any); !ok {
			return false
		}
	}
	entries, ok := material["tlogEntries"].([]any)
	if !ok {
		return false
	}
	for _, entry := range entries {
		if _, ok = entry.(map[string]any); !ok {
			return false
		}
	}
	_, ok = obj["messageSignature"].(map[string]any)
	return ok
}
