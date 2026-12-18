package ocr

import (
	"encoding/json"
	"errors"
	"path/filepath"
)

func readSealedLedger(sealed sealedFileReader, id string) (*verifiedRecords, error) {
	data, err := sealed.read("ocr/ledger.jsonl", maxLedgerBytes)
	if err != nil {
		return nil, err
	}
	line, _, err := nextLedgerLine(data)
	if err != nil {
		return nil, err
	}
	var genesis ledgerRecord
	if json.Unmarshal(line, &genesis) != nil || !filepath.IsAbs(genesis.WorkRoot) || filepath.Clean(genesis.WorkRoot) != genesis.WorkRoot || len(genesis.WorkRoot) > 4096 {
		return nil, errors.New("invalid sealed ledger genesis")
	}
	records, _, err := readLedger(data, id, genesis.WorkRoot, sealedApprovalReader(sealed))
	if err != nil {
		return nil, err
	}
	for _, record := range records.records {
		if record.Kind != "openai" {
			continue
		}
		if err = verifySealedOpenAIDebit(sealed, record); err != nil {
			return nil, err
		}
	}
	return records, nil
}

func verifySealedOpenAIDebit(sealed sealedFileReader, record ledgerRecord) error {
	data, err := sealed.read("ocr/activation/"+record.ActivationSHA256+".json", maxActivationBytes)
	if err != nil {
		return err
	}
	activation, err := decodeActivation(data, record.ActivationSHA256)
	if err != nil {
		return err
	}
	bound, reserve, err := openAIPinnedAdmission(activation, record.ImageCount, record.VisionTextBytes)
	if err != nil || bound != record.AdmittedInputTokens || reserve != record.Reserved {
		return errors.New("OpenAI admission mismatch")
	}
	return nil
}
