package ocr

import (
	"encoding/base64"
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func validateVisionResponseJSON(data []byte) error {
	if len(data) == 0 || len(data) > 50_000_000 || !validJSONUnicode(data) {
		return errors.New("invalid Vision response")
	}
	tree, err := parseProviderJSON(data, visionProvider)
	if err != nil || !tree.valid {
		return errors.New("invalid Vision response")
	}
	return nil
}

func validateVisionRequest(data []byte) (string, error) {
	invalid := func() (string, error) { return "", errors.New("invalid Vision request") }
	if _, err := steprecipe.CanonicalJSON(data); err != nil {
		return invalid()
	}
	root, err := exactCheckObject(data, "requests")
	if err != nil {
		return invalid()
	}
	requests, err := checkArray(root["requests"])
	if err != nil || len(requests) != 1 {
		return invalid()
	}
	request, err := exactCheckObject(requests[0], "image", "features", "imageContext")
	if err != nil {
		return invalid()
	}
	image, err := exactCheckObject(request["image"], "content")
	if err != nil {
		return invalid()
	}
	content, err := readCheckValue[string](image["content"])
	if err != nil || content == "" {
		return invalid()
	}
	decoded, err := base64.StdEncoding.DecodeString(content)
	if err != nil || len(decoded) == 0 || len(decoded) > maxPageBytes {
		return invalid()
	}
	features, err := checkArray(request["features"])
	if err != nil || len(features) != 1 {
		return invalid()
	}
	feature, err := exactCheckObject(features[0], "type", "model")
	if err != nil {
		return invalid()
	}
	kind, e1 := readCheckValue[string](feature["type"])
	model, e2 := readCheckValue[string](feature["model"])
	if e1 != nil || e2 != nil || kind != "DOCUMENT_TEXT_DETECTION" || model != "builtin/latest" {
		return invalid()
	}
	context, err := exactCheckObject(request["imageContext"], "languageHints")
	if err != nil {
		return invalid()
	}
	var hints []string
	if json.Unmarshal(context["languageHints"], &hints) != nil || len(hints) != 1 || hints[0] != "vi" {
		return invalid()
	}
	if err := checkWireSize("vision", len(data)); err != nil {
		return "", err
	}
	return hashLine(decoded), nil
}
