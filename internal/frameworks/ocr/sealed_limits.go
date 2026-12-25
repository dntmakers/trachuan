package ocr

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	maxBundleManifestBytes = 1024 * 1024
	maxBundleRecipeBytes   = 1024 * 1024
	maxBundleBatchesBytes  = 1024 * 1024
	maxBundlePagesBytes    = int64(maxPages) * maxPageRowBytes
	maxActivationBytes     = 1024 * 1024
	maxApprovalMemberBytes = 16384
)

func (CaptureService) MemberLimit(path string) (int64, bool) { return SealedMemberLimit(path) }

func SealedMemberLimit(path string) (int64, bool) {
	parts := strings.Split(path, "/")
	if len(parts) < 2 || parts[0] != "ocr" {
		return 0, false
	}
	switch {
	case len(parts) == 2 && parts[1] == "selection.jsonl":
		return maxSelectionBytes, true
	case len(parts) == 2 && parts[1] == "ledger.jsonl":
		return maxLedgerBytes, true
	case len(parts) == 3 && parts[1] == "activation" && strings.HasSuffix(parts[2], ".json") && validHex(strings.TrimSuffix(parts[2], ".json"), 64):
		return maxActivationBytes, true
	case len(parts) == 4 && parts[1] == "overrun-approvals" && validHex(parts[2], 64) && (parts[3] == "approval.json" || parts[3] == "cap.json"):
		return maxApprovalMemberBytes, true
	case len(parts) == 4 && validHex(parts[2], 64):
		return bundleFileLimit(parts[1], parts[3])
	case len(parts) == 5 && validHex(parts[2], 64):
		return bundleIndexedLimit(parts[1], parts[3], parts[4])
	}
	return 0, false
}

var sealedBundleLimits = map[string]map[string]int64{
	"vision":      {"manifest.json": maxBundleManifestBytes, "recipe.json": maxBundleRecipeBytes, "pages.jsonl": maxBundlePagesBytes},
	"check-input": {"manifest.json": maxBundleManifestBytes, "pages.jsonl": maxBundlePagesBytes},
	"check":       {"manifest.json": maxBundleManifestBytes, "recipe.json": maxBundleRecipeBytes, "check.json": maxCheckEvidenceBytes, "batches.json": maxBundleBatchesBytes},
	"corrected":   {"manifest.json": maxBundleManifestBytes, "recipe.json": maxBundleRecipeBytes, "correction.json": maxCheckEvidenceBytes, "batches.json": maxBundleBatchesBytes, "edits.jsonl": maxCorrectionEditBytes},
}

func bundleFileLimit(kind, name string) (int64, bool) {
	limit, ok := sealedBundleLimits[kind][name]
	return limit, ok
}

func bundleIndexedLimit(kind, dir, name string) (int64, bool) {
	switch {
	case dir == "images" && (kind == "vision" || kind == "check-input") && indexedName(name, ".jpg"):
		return maxPageBytes, true
	case dir == "replies" && (kind == "check" || kind == "corrected") && indexedName(name, ".json"):
		return maxCorrectionReplyBytes, true
	}
	return 0, false
}

func indexedName(name, ext string) bool {
	digits, ok := strings.CutSuffix(name, ext)
	n, err := strconv.Atoi(digits)
	return ok && err == nil && n > 0 && strconv.Itoa(n) == digits
}

func sealBytes(dir *os.File, name, path string, data []byte, refs map[string]fileReference) error {
	limit, ok := SealedMemberLimit(path)
	if !ok {
		return fmt.Errorf("unbounded sealed member %s", path)
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("sealed member %s exceeds its limit", path)
	}
	if err := sealWrite(dir, name, bytes.NewReader(data)); err != nil {
		return err
	}
	refs[path] = fileReference{SHA256: hashLine(data), Size: int64(len(data))}
	return nil
}
