package ocr

import (
	"encoding/hex"
	"errors"
)

func makeOpenAIDebit(root string, pages []Page, key checkerKey, activationDigest string) (ledgerRecord, error) {
	activation, err := readOpenAIActivation(root, activationDigest)
	if err != nil {
		return ledgerRecord{}, err
	}
	return makeOpenAIDebitFromActivation(pages, key, activationDigest, activation)
}

func makeOpenAIDebitFromActivation(pages []Page, key checkerKey, activationDigest string, activation openAIActivation) (ledgerRecord, error) {
	_, recipe, err := encodeOpenAICheckerRecipe()
	if err != nil || key.Recipe != recipe {
		return ledgerRecord{}, errors.New("invalid OpenAI checker recipe")
	}
	keyDigest, err := key.digest()
	if err != nil {
		return ledgerRecord{}, err
	}
	pairs, err := pageSetHash(pages)
	if err != nil {
		return ledgerRecord{}, err
	}
	var textBytes int64
	for _, page := range pages {
		textBytes += int64(len(page.Text))
	}
	bound, reserve, err := openAIPinnedAdmission(activation, int64(len(pages)), textBytes)
	if err != nil {
		return ledgerRecord{}, err
	}
	body, err := openaiBody(pages)
	if err != nil {
		return ledgerRecord{}, err
	}
	return ledgerRecord{CheckKey: keyDigest, InputDigest: hex.EncodeToString(pairs[:]), RecipeSHA256: recipe, ActivationSHA256: activationDigest, ImageCount: int64(len(pages)), VisionTextBytes: textBytes, AdmittedInputTokens: bound, CreateBodySHA256: hashLine(body), Reserved: reserve}, nil
}

func validateOpenAIReplayDebit(record ledgerRecord) error {
	_, recipe, err := encodeOpenAICheckerRecipe()
	if err != nil || record.TermsID != openAITermsID || record.RecipeSHA256 != recipe || !validHex(record.ActivationSHA256, 64) || !validHex(record.CreateBodySHA256, 64) || record.ImageCount < 1 || record.ImageCount > maxPages || record.VisionTextBytes < 0 || record.VisionTextBytes > record.ImageCount*maxPageTextBytes || record.AdmittedInputTokens < 1 || record.AdmittedInputTokens > int64(currentOpenAIRecipe().MaxInputTokens) || record.Reserved != 10*record.AdmittedInputTokens+50*int64(currentOpenAIRecipe().MaxOutputTokens) || record.Units != 0 {
		return errors.New("invalid OpenAI debit")
	}
	return nil
}

func validateOpenAIDebit(root string, pages []Page, key checkerKey, record ledgerRecord) error {
	expected, err := makeOpenAIDebit(root, pages, key, record.ActivationSHA256)
	if err != nil {
		return err
	}
	return matchOpenAIDebit(record, expected)
}

func matchOpenAIDebit(record, expected ledgerRecord) error {
	if record.CheckKey != expected.CheckKey || record.InputDigest != expected.InputDigest || record.RecipeSHA256 != expected.RecipeSHA256 || record.ActivationSHA256 != expected.ActivationSHA256 || record.ImageCount != expected.ImageCount || record.VisionTextBytes != expected.VisionTextBytes || record.AdmittedInputTokens != expected.AdmittedInputTokens || record.CreateBodySHA256 != expected.CreateBodySHA256 || record.Reserved != expected.Reserved {
		return errors.New("OpenAI debit binding mismatch")
	}
	return nil
}
