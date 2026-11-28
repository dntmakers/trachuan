package ocr

import (
	"encoding/json"
	"errors"
	"strings"
)

type visionFailure struct{ kind string }

func (e visionFailure) Error() string { return "Vision response rejected" }

func visionErrorObject(object map[string]json.RawMessage) (bool, error) {
	for key, raw := range object {
		if !strings.EqualFold(key, "error") {
			continue
		}
		if key != "error" {
			return false, errors.New("invalid Vision error field")
		}
		if string(raw) == "null" {
			return false, nil
		}
		var value map[string]json.RawMessage
		if json.Unmarshal(raw, &value) != nil || value == nil {
			return false, errors.New("invalid Vision error object")
		}
		return true, nil
	}
	return false, nil
}

func visionHasProviderError(data []byte) (bool, error) {
	var root map[string]json.RawMessage
	if json.Unmarshal(data, &root) != nil || root == nil {
		return false, errors.New("invalid Vision response")
	}
	found, err := visionErrorObject(root)
	if err != nil || found {
		return found, err
	}
	raw, ok := root["responses"]
	if !ok {
		return false, nil
	}
	var responses []json.RawMessage
	if json.Unmarshal(raw, &responses) != nil || responses == nil {
		return false, errors.New("invalid Vision responses")
	}
	for _, response := range responses {
		var item map[string]json.RawMessage
		if json.Unmarshal(response, &item) != nil || item == nil {
			return false, errors.New("invalid Vision response item")
		}
		found, err = visionErrorObject(item)
		if err != nil || found {
			return found, err
		}
	}
	return false, nil
}
