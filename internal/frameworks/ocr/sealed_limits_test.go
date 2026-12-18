package ocr

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSealedMemberLimit_UsesReaderBounds(t *testing.T) {
	digest := strings.Repeat("a", 64)
	for path, want := range map[string]int64{
		"ocr/selection.jsonl":                                maxSelectionBytes,
		"ocr/ledger.jsonl":                                   maxLedgerBytes,
		"ocr/activation/" + digest + ".json":                 1024 * 1024,
		"ocr/overrun-approvals/" + digest + "/approval.json": 16384,
		"ocr/overrun-approvals/" + digest + "/cap.json":      16384,
		"ocr/vision/" + digest + "/manifest.json":            1024 * 1024,
		"ocr/vision/" + digest + "/recipe.json":              1024 * 1024,
		"ocr/vision/" + digest + "/pages.jsonl":              int64(maxPages) * maxPageRowBytes,
		"ocr/vision/" + digest + "/images/12.jpg":            maxPageBytes,
		"ocr/check-input/" + digest + "/manifest.json":       1024 * 1024,
		"ocr/check-input/" + digest + "/pages.jsonl":         int64(maxPages) * maxPageRowBytes,
		"ocr/check-input/" + digest + "/images/1.jpg":        maxPageBytes,
		"ocr/check/" + digest + "/manifest.json":             1024 * 1024,
		"ocr/check/" + digest + "/recipe.json":               1024 * 1024,
		"ocr/check/" + digest + "/check.json":                16 * 1024 * 1024,
		"ocr/check/" + digest + "/batches.json":              1024 * 1024,
		"ocr/check/" + digest + "/replies/3.json":            262144,
		"ocr/corrected/" + digest + "/manifest.json":         1024 * 1024,
		"ocr/corrected/" + digest + "/recipe.json":           1024 * 1024,
		"ocr/corrected/" + digest + "/correction.json":       maxCheckEvidenceBytes,
		"ocr/corrected/" + digest + "/batches.json":          1024 * 1024,
		"ocr/corrected/" + digest + "/edits.jsonl":           maxCorrectionEditBytes,
		"ocr/corrected/" + digest + "/replies/1.json":        maxCorrectionReplyBytes,
	} {
		got, ok := SealedMemberLimit(path)
		require.True(t, ok, path)
		require.Equal(t, want, got, path)
		got, ok = CaptureService{}.MemberLimit(path)
		require.True(t, ok, path)
		require.Equal(t, want, got, path)
	}
	require.Greater(t, int64(maxPages)*maxPageRowBytes, int64(70<<20))
	for _, path := range []string{
		"ocr/evidence",
		"ocr/vision/" + digest + "/check.json",
		"ocr/check/" + digest + "/pages.jsonl",
		"ocr/check-input/" + digest + "/recipe.json",
		"ocr/vision/" + digest + "/replies/1.json",
		"ocr/check/" + digest + "/images/1.jpg",
		"ocr/vision/" + digest + "/images/01.jpg",
		"ocr/vision/" + digest + "/images/0.jpg",
		"ocr/vision/" + digest + "/images/1.png",
		"ocr/vision/" + strings.Repeat("A", 64) + "/pages.jsonl",
		"ocr/vision/short/pages.jsonl",
		"ocr/activation/" + digest + ".txt",
		"ocr/overrun-approvals/" + digest + "/other.json",
		"ocr/unknown/" + digest + "/manifest.json",
		"ocr/vision/" + digest + "/images/1.jpg/extra",
		"files/ocr/selection.jsonl",
		"ocr/../ocr/selection.jsonl",
	} {
		_, ok := SealedMemberLimit(path)
		require.False(t, ok, path)
	}
}
