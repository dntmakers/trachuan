package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"danny.vn/trachuan/internal/releaseverify"
)

func sealedVisionPrefix(ocr *os.File, digest string) (ledgerPrefix, error) {
	parent, err := sealDirectory(ocr, "vision", false)
	if err != nil {
		return ledgerPrefix{}, err
	}
	defer func() { _ = parent.Close() }()
	dir, err := sealDirectory(parent, digest, false)
	if err != nil {
		return ledgerPrefix{}, err
	}
	defer func() { _ = dir.Close() }()
	data, err := readPrivateAt(dir, "manifest.json", maxBundleManifestBytes)
	if err != nil {
		return ledgerPrefix{}, err
	}
	if hashLine(data) != digest {
		return ledgerPrefix{}, errors.New("sealed Vision manifest mismatch")
	}
	manifest, err := decodeVisionManifest(data)
	return manifest.Ledger, err
}

func sealLedger(source, ledgerFile *os.File, approvals approvalReader, output *os.File, prefixes []ledgerPrefix, refs map[string]fileReference) error {
	if ledgerFile == nil || approvals == nil {
		return errors.New("missing OCR ledger or approval reader")
	}
	if err := releaseverify.ValidatePrivateFile(ledgerFile); err != nil {
		return err
	}
	maxSequence := int64(-1)
	expected := make(map[int64]string, len(prefixes))
	for _, prefix := range prefixes {
		if !validLedgerPrefix(prefix) || prefix.LedgerID != prefixes[0].LedgerID {
			return errors.New("invalid OCR ledger prefix")
		}
		if digest, ok := expected[prefix.Sequence]; ok && digest != prefix.SHA256 {
			return errors.New("conflicting OCR ledger prefixes")
		}
		expected[prefix.Sequence] = prefix.SHA256
		if prefix.Sequence > maxSequence {
			maxSequence = prefix.Sequence
		}
	}
	data, err := io.ReadAll(io.NewSectionReader(ledgerFile, 0, maxLedgerBytes+1))
	if err != nil {
		return fmt.Errorf("read OCR ledger: %w", err)
	}
	rest := data
	for sequence := int64(0); sequence <= maxSequence; sequence++ {
		line, remaining, e := nextLedgerLine(rest)
		if e != nil {
			return fmt.Errorf("read OCR ledger prefix: %w", e)
		}
		if digest, ok := expected[sequence]; ok && hashLine(line) != digest {
			return errors.New("OCR ledger prefix digest mismatch")
		}
		rest = remaining
	}
	size := len(data) - len(rest)
	if int64(size) > maxLedgerBytes {
		return errors.New("OCR ledger prefix too large")
	}
	data = data[:size]
	first, _, err := nextLedgerLine(data)
	if err != nil {
		return err
	}
	var genesis ledgerRecord
	if err = json.Unmarshal(first, &genesis); err != nil {
		return fmt.Errorf("decode OCR ledger genesis: %w", err)
	}
	records, _, err := readLedger(data, prefixes[0].LedgerID, genesis.WorkRoot, approvals)
	if err != nil {
		return fmt.Errorf("verify OCR ledger prefix: %w", err)
	}
	for _, record := range records.records {
		if record.Kind == "openai" {
			if err = sealActivation(source, output, record, refs); err != nil {
				return fmt.Errorf("seal OpenAI activation: %w", err)
			}
		}
		if record.OverrunApproval != "" {
			if err = sealApproval(source, output, record.OverrunApproval, approvals, refs); err != nil {
				return err
			}
		}
	}
	if err = sealWrite(output, "ledger.jsonl", bytes.NewReader(data)); err != nil {
		return err
	}
	refs["ocr/ledger.jsonl"] = fileReference{SHA256: hashLine(data), Size: int64(len(data))}
	return nil
}

func sealApproval(source, output *os.File, digest string, read approvalReader, refs map[string]fileReference) error {
	if !validHex(digest, 64) {
		return errors.New("invalid approval digest")
	}
	if _, ok := refs["ocr/overrun-approvals/"+digest+"/approval.json"]; ok {
		return nil
	}
	approval, capData, err := read(digest)
	if err != nil {
		return fmt.Errorf("verify approval: %w", err)
	}
	parent, err := sealDirectory(source, "overrun-approvals", false)
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	src, err := sealDirectory(parent, digest, false)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	approvalData, err := readPrivateAt(src, "approval.json", maxApprovalMemberBytes)
	if err != nil {
		return err
	}
	canonical, err := json.Marshal(approval)
	if err != nil || !bytes.Equal(approvalData, canonical) || hashLine(approvalData) != digest {
		return errors.New("approval changed while sealing")
	}
	actualCap, err := readPrivateAt(src, "cap.json", maxApprovalMemberBytes)
	if err != nil {
		return err
	}
	if !bytes.Equal(actualCap, capData) || hashLine(actualCap) != approval.Cap {
		return errors.New("approval cap changed while sealing")
	}
	targetParent, err := sealDirectory(output, "overrun-approvals", true)
	if err != nil {
		return err
	}
	defer func() { _ = targetParent.Close() }()
	target, err := sealDirectory(targetParent, digest, true)
	if err != nil {
		return err
	}
	defer func() { _ = target.Close() }()
	for name, data := range map[string][]byte{"approval.json": approvalData, "cap.json": actualCap} {
		if err = sealWrite(target, name, bytes.NewReader(data)); err != nil {
			return err
		}
		refs["ocr/overrun-approvals/"+digest+"/"+name] = fileReference{SHA256: hashLine(data), Size: int64(len(data))}
	}
	return nil
}
