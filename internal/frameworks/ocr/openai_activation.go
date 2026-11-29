package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
)

func encodeOpenAIActivation(a openAIActivation) ([]byte, string, error) {
	if a.SchemaVersion != 1 || !validHex(a.RecipeSHA256, 64) || a.AccountProfile != "openai-frameworks-standard" || a.PageCount < 1 || a.PageCount > maxPages || !validHex(a.FramingRequestSHA256, 64) || a.FramingInputTokens < 1 || a.TextAddedBytes < 1 || a.TextBaselineInputTokens < 1 || a.TextSampleInputTokens <= a.TextBaselineInputTokens || a.TextAddedBytes/2 < a.TextSampleInputTokens-a.TextBaselineInputTokens {
		return nil, "", errors.New("invalid OpenAI activation")
	}
	data, err := json.Marshal(a)
	if err != nil || len(data) > 1024*1024 {
		return nil, "", errors.New("invalid OpenAI activation")
	}
	return data, hashLine(data), nil
}

func writeOpenAIActivation(root string, a openAIActivation) (string, error) {
	data, digest, err := encodeOpenAIActivation(a)
	if err != nil {
		return "", err
	}
	if err = canonicalDirectory(root); err != nil {
		return "", err
	}
	parent := filepath.Join(root, "ocr")
	if err = checkOCRDirectory(parent); err != nil {
		return "", err
	}
	sequence := &ledgerSequence{}
	path, err := sequence.ensureChildDirectory(parent, "activation")
	if err != nil {
		return "", err
	}
	if err = checkOCRDirectory(path); err != nil {
		return "", err
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = dir.Close() }()
	if err = verifyDirectoryIdentity(path, dir); err != nil {
		return "", err
	}
	if err = sequence.publishStateAt(dir, digest+".json", data, false); err != nil {
		return "", err
	}
	return digest, nil
}

func readOpenAIActivation(root, digest string) (openAIActivation, error) {
	var a openAIActivation
	if !validHex(digest, 64) {
		return a, errors.New("invalid OpenAI activation digest")
	}
	if err := canonicalDirectory(root); err != nil {
		return a, err
	}
	path := filepath.Join(root, "ocr", "activation")
	if err := checkOCRDirectory(path); err != nil {
		return a, err
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return a, err
	}
	defer func() { _ = dir.Close() }()
	data, err := readPrivateAt(dir, digest+".json", 1024*1024)
	if err != nil {
		return a, err
	}
	if hashLine(data) != digest || json.Unmarshal(data, &a) != nil {
		return openAIActivation{}, errors.New("invalid OpenAI activation")
	}
	canonical, _, err := encodeOpenAIActivation(a)
	if err != nil || !bytes.Equal(data, canonical) {
		return openAIActivation{}, errors.New("invalid OpenAI activation")
	}
	return a, nil
}
