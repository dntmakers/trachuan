package ocr

import (
	"os"
	"path/filepath"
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

func TestStageShapes_ReadTheSealedLimitTable(t *testing.T) {
	digest := strings.Repeat("a", 64)
	for label, shape := range map[string]stageShape{
		"bundle":     bundleStageShape(),
		"evidence":   agentEvidenceStageShape(),
		"correction": correctionEvidenceStageShape(),
		"corrected":  correctedBundleStageShape(),
	} {
		for name, limit := range shape.limits {
			matched := false
			for _, kind := range []string{"vision", "check-input", "check", "corrected"} {
				if want, ok := SealedMemberLimit("ocr/" + kind + "/" + digest + "/" + name); ok && want == limit {
					matched = true
				}
			}
			require.True(t, matched, label+" "+name)
		}
	}
}

func TestSealMember_RefusesPathWithoutTableEntry(t *testing.T) {
	digest := strings.Repeat("b", 64)
	ref := fileReference{SHA256: hashLine([]byte("x")), Size: 1}
	for _, path := range []string{
		"ocr/vision/" + digest + "/extra.json",
		"ocr/check/" + digest + "/images/1.jpg",
		"ocr/activation/" + digest + ".txt",
		"files/ocr/selection.jsonl",
	} {
		refs := map[string]fileReference{}
		err := sealMember(nil, nil, "x", path, ref, refs)
		require.ErrorContains(t, err, "unbounded sealed member", path)
		require.Empty(t, refs, path)
	}
}

func TestSealBytes_ChecksTheTableBeforeWriting(t *testing.T) {
	digest := strings.Repeat("c", 64)
	activation := "ocr/activation/" + digest + ".json"
	dir, err := os.Open(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = dir.Close() })
	refs := map[string]fileReference{}
	require.NoError(t, sealBytes(dir, "ok.json", activation, []byte("{}"), refs))
	require.Equal(t, fileReference{SHA256: hashLine([]byte("{}")), Size: 2}, refs[activation])
	for _, tc := range []struct {
		name, path, message string
		data                []byte
	}{
		{"txt", "ocr/activation/" + digest + ".txt", "unbounded sealed member", []byte("{}")},
		{"other", "ocr/overrun-approvals/" + digest + "/x.json", "unbounded sealed member", []byte("{}")},
		{"oversize", "ocr/overrun-approvals/" + digest + "/cap.json", "exceeds its limit", make([]byte, maxApprovalMemberBytes+1)},
	} {
		other := map[string]fileReference{}
		require.ErrorContains(t, sealBytes(dir, tc.name, tc.path, tc.data, other), tc.message, tc.path)
		require.Empty(t, other, tc.path)
		require.NoFileExists(t, filepath.Join(dir.Name(), tc.name), tc.path)
	}
}
