package ocr

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
)

type correctionMembers struct {
	evidence []byte
	batches  []byte
	replies  [][]byte
	edits    []byte
}

type correctedBundle struct {
	manifestBytes []byte
	manifest      correctionManifest
	correctionMembers
}

func readCorrectionMember(sealed *sealedFileReader, dir *os.File, path, name string, ref fileReference, limit int64) ([]byte, error) {
	var data []byte
	err := verifySourceMember(sealed, dir, path, name, ref, limit, func(r io.Reader) error {
		var e error
		data, e = io.ReadAll(r)
		return e
	})
	return data, err
}

func readCorrectionReplies(sealed *sealedFileReader, path string, refs []fileReference) ([][]byte, error) {
	repliesPath := filepath.Join(path, "replies")
	dir, err := releaseverify.OpenPrivateDirectory(repliesPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	expected := make(map[string]bool, len(refs))
	replies := make([][]byte, len(refs))
	for i, ref := range refs {
		name := strconv.Itoa(i+1) + ".json"
		expected[name] = true
		if replies[i], err = readCorrectionMember(sealed, dir, repliesPath, name, ref, maxCorrectionReplyBytes); err != nil {
			return nil, err
		}
	}
	if err = bundleEntries(dir, expected); err != nil {
		return nil, err
	}
	return replies, verifyDirectoryIdentity(repliesPath, dir)
}

func readCorrectionMembers(sealed *sealedFileReader, dir *os.File, path string, evidence, batches, edits fileReference, replies []fileReference) (correctionMembers, error) {
	var m correctionMembers
	var err error
	if m.evidence, err = readCorrectionMember(sealed, dir, path, "correction.json", evidence, maxCheckEvidenceBytes); err != nil {
		return m, err
	}
	if m.batches, err = readCorrectionMember(sealed, dir, path, "batches.json", batches, maxBundleBatchesBytes); err != nil {
		return m, err
	}
	if m.edits, err = readCorrectionMember(sealed, dir, path, "edits.jsonl", edits, maxCorrectionEditBytes); err != nil {
		return m, err
	}
	m.replies, err = readCorrectionReplies(sealed, path, replies)
	return m, err
}

func readCorrectedBundleDirectory(path string, sealed *sealedFileReader) (correctedBundle, error) {
	var b correctedBundle
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return b, err
	}
	defer func() { _ = dir.Close() }()
	if b.manifestBytes, err = readBundleManifest(dir, path, sealed); err != nil {
		return b, err
	}
	if b.manifest, err = decodeCorrectionManifest(b.manifestBytes); err != nil {
		return b, err
	}
	m := b.manifest
	if err = verifySourceMember(sealed, dir, path, "recipe.json", m.Recipe, maxBundleRecipeBytes, nil); err != nil {
		return b, err
	}
	if b.correctionMembers, err = readCorrectionMembers(sealed, dir, path, m.Evidence, m.Batches, m.Edits, m.Replies); err != nil {
		return b, err
	}
	if err = bundleEntries(dir, map[string]bool{"manifest.json": true, "recipe.json": true, "correction.json": true, "batches.json": true, "replies": true, "edits.jsonl": true}); err != nil {
		return b, err
	}
	return b, verifyDirectoryIdentity(path, dir)
}

func readCorrectionEvidenceDirectory(path, run string) (correctionMembers, error) {
	var m correctionMembers
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return m, err
	}
	defer func() { _ = dir.Close() }()
	raw, err := readPrivateAt(dir, "correction.json", maxCheckEvidenceBytes)
	if err != nil {
		return m, err
	}
	evidence, err := decodeCorrectionEvidence(raw, run)
	if err != nil {
		return m, err
	}
	batches, err := readPrivateAt(dir, "batches.json", maxBundleBatchesBytes)
	if err != nil {
		return m, err
	}
	if hashLine(batches) != evidence.BatchesSHA256 {
		return m, errors.New("invalid correction evidence batches")
	}
	ref := fileReference{SHA256: evidence.BatchesSHA256, Size: int64(len(batches))}
	evidenceRef := fileReference{SHA256: hashLine(raw), Size: int64(len(raw))}
	if m, err = readCorrectionMembers(nil, dir, path, evidenceRef, ref, evidence.Edits, evidence.Replies); err != nil {
		return m, err
	}
	if err = bundleEntries(dir, map[string]bool{"correction.json": true, "batches.json": true, "replies": true, "edits.jsonl": true}); err != nil {
		return m, err
	}
	return m, verifyDirectoryIdentity(path, dir)
}
