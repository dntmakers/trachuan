package ocr

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func sealCorrection(source, output *os.File, row captureRow, refs map[string]fileReference) ([]ledgerPrefix, error) {
	c := row.correction
	if source == nil || c == nil || row.Vision.Status != "verified" {
		return nil, errors.New("invalid correction seal")
	}
	if err := verifyDirectoryIdentity(c.root, source); err != nil {
		return nil, err
	}
	dir, closeAll, err := openResolvedDirectory(source, c.root, c.path)
	defer closeAll()
	if err != nil {
		return nil, err
	}
	correction, err := sealCorrectedDirectory(dir, output, c.choice.manifestSHA256, refs)
	if err != nil {
		return nil, err
	}
	sourceCheck, err := sealResolvedCheck(source, output, c.root, c.sourcePath, c.choice.sourceCheckManifestSHA256, refs)
	if err != nil {
		return nil, err
	}
	check, err := sealResolvedCheck(source, output, c.root, c.checkPath, c.choice.checkManifestSHA256, refs)
	if err != nil {
		return nil, err
	}
	if correction.VisionManifestSHA256 != *row.Vision.ManifestSHA256 || sourceCheck.VisionManifestSHA256 != correction.VisionManifestSHA256 || correction.SourceCheckManifestSHA256 != c.choice.sourceCheckManifestSHA256 || check.SchemaVersion != 3 || check.CorrectedManifestSHA256 != c.choice.manifestSHA256 {
		return nil, errors.New("sealed correction binding mismatch")
	}
	return []ledgerPrefix{correction.Ledger, sourceCheck.Ledger, check.Ledger}, nil
}

func sealCorrectedDirectory(dir, output *os.File, digest string, refs map[string]fileReference) (correctionManifest, error) {
	data, err := readPrivateAt(dir, "manifest.json", 1024*1024)
	if err != nil {
		return correctionManifest{}, err
	}
	if !validHex(digest, 64) || hashLine(data) != digest {
		return correctionManifest{}, errors.New("sealed correction manifest mismatch")
	}
	m, err := decodeCorrectionManifest(data)
	if err != nil {
		return correctionManifest{}, err
	}
	parent, err := sealDirectory(output, "corrected", true)
	if err != nil {
		return m, err
	}
	defer func() { _ = parent.Close() }()
	target, err := sealDirectory(parent, digest, true)
	if err != nil {
		return m, err
	}
	defer func() { _ = target.Close() }()
	prefix := "ocr/corrected/" + digest + "/"
	members := []struct {
		name  string
		ref   fileReference
		limit int64
	}{
		{"manifest.json", fileReference{SHA256: digest, Size: int64(len(data))}, 1024 * 1024},
		{"recipe.json", m.Recipe, 1024 * 1024},
		{"correction.json", m.Evidence, maxCheckEvidenceBytes},
		{"batches.json", m.Batches, 1024 * 1024},
		{"edits.jsonl", m.Edits, maxCorrectionEditBytes},
	}
	for _, member := range members {
		if err = sealMember(dir, target, member.name, prefix+member.name, member.ref, member.limit, refs); err != nil {
			return m, err
		}
	}
	return m, sealReplies(dir, target, prefix, m.Replies, refs)
}

func sealReplies(dir, target *os.File, prefix string, replies []fileReference, refs map[string]fileReference) error {
	src, err := sealDirectory(dir, "replies", false)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	dst, err := sealDirectory(target, "replies", true)
	if err != nil {
		return err
	}
	defer func() { _ = dst.Close() }()
	for i, ref := range replies {
		name := strconv.Itoa(i+1) + ".json"
		if err = sealMember(src, dst, name, prefix+"replies/"+name, ref, maxCorrectionReplyBytes, refs); err != nil {
			return err
		}
	}
	return nil
}

func verifyCapturedSelection(root string, reg *registry.Registry, refs map[string]fileReference, waivers *waiverFile, rows []captureRow) error {
	bound := make(map[string]string, len(refs))
	for path, ref := range refs {
		bound[path] = ref.SHA256
	}
	decisions, err := ocrGateParsed(root, reg, bound, waivers, 2, true)
	if err != nil {
		return fmt.Errorf("verify sealed OCR selection: %w", err)
	}
	for _, row := range rows {
		decision := decisions[EditionKey{Code: row.Code, Version: row.Version}]
		if !row.optIn {
			continue
		}
		if (row.correction != nil) != decision.Corrected || (row.correction != nil && !slices.Equal(decision.Pages, row.correction.choice.decision.Pages)) {
			return errors.New("sealed OCR selection differs from capture")
		}
	}
	return nil
}
