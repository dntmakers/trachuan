package ocr

import (
	"errors"
	"unicode/utf8"
)

func checkerEnvelopeText(tree *providerValue) (string, error) {
	if tree == nil || !tree.valid {
		return "", errors.New("invalid checker response")
	}
	stop, err := tree.field("stop_reason")
	if err != nil {
		return "", err
	}
	reason, err := stop.text()
	if err != nil || reason != "end_turn" {
		return "", errors.New("incomplete checker response")
	}
	content, err := tree.field("content")
	if err != nil || content == nil || content.kind != 'a' {
		return "", errors.New("invalid checker response")
	}
	text := ""
	for _, block := range content.array {
		kind, err := block.field("type")
		if err != nil {
			return "", err
		}
		name, err := kind.text()
		if err != nil {
			return "", err
		}
		switch name {
		case "thinking", "redacted_thinking":
		case "text":
			value, err := block.field("text")
			if err != nil {
				return "", err
			}
			current, err := value.text()
			if err != nil || text != "" || current == "" {
				return "", errors.New("invalid checker response")
			}
			text = current
		default:
			return "", errors.New("invalid checker response")
		}
	}
	if text == "" || !utf8.ValidString(text) {
		return "", errors.New("invalid checker response")
	}
	return text, nil
}

func tokenCountFromProvider(tree *providerValue) (int64, error) {
	if tree == nil || !tree.valid {
		return 0, errors.New("invalid Claude token count")
	}
	value, err := tree.field("input_tokens")
	if err != nil {
		return 0, err
	}
	count, err := value.integer()
	if err != nil || count <= 0 {
		return 0, errors.New("invalid Claude token count")
	}
	return count, nil
}
