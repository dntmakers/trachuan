package ocr

import (
	"encoding/json"
	"errors"
	"unicode/utf8"
)

type visionBundleKey struct {
	Code    string `json:"code"`
	Version string `json:"version"`
	PDF     string `json:"pdf_sha256"`
	Recipe  string `json:"recipe_sha256"`
	Terms   string `json:"terms_sha256"`
}

func (key visionBundleKey) digest() (string, error) {
	if key.Code == "" || key.Version == "" || !utf8.ValidString(key.Code) || !utf8.ValidString(key.Version) || !validHex(key.PDF, 64) || !validHex(key.Recipe, 64) || !validHex(key.Terms, 64) {
		return "", errors.New("invalid Vision bundle key")
	}
	data, err := json.Marshal(key)
	if err != nil {
		return "", errors.New("cannot encode Vision bundle key")
	}
	return hashLine(data), nil
}
