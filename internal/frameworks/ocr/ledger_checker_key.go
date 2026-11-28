package ocr

import (
	"encoding/json"
	"errors"
)

type checkerKey struct {
	VisionManifest string `json:"vision_manifest"`
	Recipe         string `json:"recipe"`
	Terms          string `json:"terms"`
}

func (key checkerKey) digest() (string, error) {
	if !validHex(key.VisionManifest, 64) || !validHex(key.Recipe, 64) || !validHex(key.Terms, 64) {
		return "", errors.New("invalid checker bundle key")
	}
	data, err := json.Marshal(key)
	if err != nil {
		return "", errors.New("cannot encode checker bundle key")
	}
	return hashLine(data), nil
}
