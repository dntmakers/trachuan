package ocr

import "errors"

type visionFailure struct{ kind string }

func (e visionFailure) Error() string { return "Vision response rejected" }

func visionErrorObject(object *providerValue) (bool, error) {
	value, err := object.field("error")
	if err != nil {
		return false, err
	}
	if value == nil || value.isNull() {
		return false, nil
	}
	if value.kind != 'o' {
		return false, errors.New("invalid Vision error object")
	}
	return true, nil
}

func visionHasProviderError(root *providerValue) (bool, error) {
	found, err := visionErrorObject(root)
	if err != nil || found {
		return found, err
	}
	responses, err := root.field("responses")
	if err != nil {
		return false, err
	}
	if responses == nil {
		return false, nil
	}
	if responses.kind != 'a' {
		return false, errors.New("invalid Vision responses")
	}
	for _, response := range responses.array {
		found, err = visionErrorObject(response)
		if err != nil || found {
			return found, err
		}
	}
	return false, nil
}

func visionText(root *providerValue) (string, error) {
	responses, err := root.field("responses")
	if err != nil || responses == nil || responses.kind != 'a' || len(responses.array) != 1 {
		return "", errors.New("invalid Vision responses")
	}
	annotation, err := responses.array[0].field("fullTextAnnotation")
	if err != nil {
		return "", err
	}
	if annotation == nil || annotation.isNull() {
		return "", nil
	}
	text, err := annotation.field("text")
	if err != nil {
		return "", err
	}
	if text == nil {
		return "", nil
	}
	reading, err := text.text()
	if err != nil || len(reading) > maxPageTextBytes {
		return "", errors.New("invalid Vision text")
	}
	return reading, nil
}
