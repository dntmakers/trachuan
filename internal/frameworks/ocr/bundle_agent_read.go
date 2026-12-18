package ocr

import (
	"os"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
)

func verifyAgentBundleMembers(sealed *sealedFileReader, dir *os.File, path string, manifest checkManifest) error {
	if err := verifySourceMember(sealed, dir, path, "batches.json", *manifest.Batches, maxBundleBatchesBytes, nil); err != nil {
		return err
	}
	repliesPath := filepath.Join(path, "replies")
	replies, err := releaseverify.OpenPrivateDirectory(repliesPath)
	if err != nil {
		return err
	}
	defer func() { _ = replies.Close() }()
	expected := make(map[string]bool, len(manifest.Replies))
	for i, ref := range manifest.Replies {
		name := strconv.Itoa(i+1) + ".json"
		expected[name] = true
		if err = verifySourceMember(sealed, replies, repliesPath, name, ref, maxCorrectionReplyBytes, nil); err != nil {
			return err
		}
	}
	return bundleEntries(replies, expected)
}
