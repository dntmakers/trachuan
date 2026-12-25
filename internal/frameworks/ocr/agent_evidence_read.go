package ocr

import (
	"bytes"
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/releaseverify"
)

func readAgentEvidenceDirectory(path, run string) (agentEvidence, error) {
	var result agentEvidence
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return result, err
	}
	defer func() { _ = dir.Close() }()
	raw, err := readPrivateAt(dir, "check.json", maxCheckEvidenceBytes)
	if err != nil {
		return result, err
	}
	result, err = decodeAgentEvidence(raw, run)
	if err != nil {
		return result, err
	}
	batches, err := readPrivateAt(dir, "batches.json", maxBundleBatchesBytes)
	if err != nil {
		return result, err
	}
	if hashLine(batches) != result.BatchesSHA256 {
		return result, errors.New("invalid agent evidence batches")
	}
	ref := fileReference{SHA256: result.BatchesSHA256, Size: int64(len(batches))}
	if err = verifyAgentBundleMembers(nil, dir, path, checkManifest{Batches: &ref, Replies: result.Replies}); err != nil {
		return result, err
	}
	if err = bundleEntries(dir, map[string]bool{"check.json": true, "batches.json": true, "replies": true}); err != nil {
		return result, err
	}
	if err = verifyDirectoryIdentity(path, dir); err != nil {
		return result, err
	}
	return result, nil
}

func decodeAgentEvidence(raw []byte, run string) (agentEvidence, error) {
	var result agentEvidence
	if len(raw) > maxCheckEvidenceBytes || json.Unmarshal(raw, &result) != nil {
		return result, errors.New("invalid agent evidence")
	}
	canonical, err := encodeAgentEvidence(result)
	if err != nil || !bytes.Equal(raw, canonical) || result.Result.Coverage == nil || result.Result.Findings == nil || (result.SchemaVersion != 1 && result.SchemaVersion != 2) || result.RunID != run || !validHex(run, 32) || !validHex(result.CheckKey, 64) || !validHex(result.InputSHA256, 64) || !validHex(result.BatchesSHA256, 64) || result.ModelID == "" || len(result.ModelID) > 256 || !validCheckString(result.ModelID) || len(result.Receipts) == 0 || len(result.Receipts) != len(result.Replies) || len(result.Replies) > 63 {
		return result, errors.New("invalid agent evidence")
	}
	for i, receipt := range result.Receipts {
		ref := result.Replies[i]
		if receipt.Batch != i+1 || receipt.ModelID != result.ModelID || receipt.SHA256 != ref.SHA256 || receipt.Size != ref.Size || !validFileReference(ref) || ref.Size < 1 || ref.Size > maxCorrectionReplyBytes {
			return result, errors.New("invalid agent evidence receipt")
		}
		if _, err = utcTime(receipt.DispatchedAt); err != nil {
			return result, err
		}
	}
	return result, nil
}
