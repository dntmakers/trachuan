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
	if source == nil || c == nil || row.Vision.Status != "verified" || len(c.chain) < 1 || c.chain[0].kind != "check" {
		return nil, errors.New("invalid correction seal")
	}
	if err := verifyDirectoryIdentity(c.root, source); err != nil {
		return nil, err
	}
	vision := *row.Vision.ManifestSHA256
	var prefixes []ledgerPrefix
	bundles := append(slices.Clone(c.chain), chainBundle{kind: "corrected", digest: c.choice.manifestSHA256, path: c.path}, chainBundle{kind: "check", digest: c.choice.checkManifestSHA256, path: c.checkPath})
	prior := ""
	for i, b := range bundles {
		if b.kind == "check" {
			check, err := sealResolvedCheck(source, output, c.root, b.path, b.digest, refs)
			if err != nil {
				return nil, err
			}
			if (check.SchemaVersion == 3) != (i > 0) || (i == 0 && check.VisionManifestSHA256 != vision) || (i > 0 && check.CorrectedManifestSHA256 != prior) {
				return nil, errors.New("sealed correction binding mismatch")
			}
			prefixes, prior = append(prefixes, check.Ledger), b.digest
			continue
		}
		dir, closeAll, err := openResolvedDirectory(source, c.root, b.path)
		if err != nil {
			closeAll()
			return nil, err
		}
		correction, err := sealCorrectedDirectory(dir, output, b.digest, refs)
		closeAll()
		if err != nil {
			return nil, err
		}
		if correction.VisionManifestSHA256 != vision || correction.SourceCheckManifestSHA256 != prior {
			return nil, errors.New("sealed correction binding mismatch")
		}
		prefixes, prior = append(prefixes, correction.Ledger), b.digest
	}
	if c.chain[len(c.chain)-1].digest != c.choice.sourceCheckManifestSHA256 {
		return nil, errors.New("sealed correction binding mismatch")
	}
	return prefixes, nil
}

func sealCorrectedDirectory(dir, output *os.File, digest string, refs map[string]fileReference) (correctionManifest, error) {
	data, err := readPrivateAt(dir, "manifest.json", maxBundleManifestBytes)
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
		{"manifest.json", fileReference{SHA256: digest, Size: int64(len(data))}, maxBundleManifestBytes},
		{"recipe.json", m.Recipe, maxBundleRecipeBytes},
		{"correction.json", m.Evidence, maxCheckEvidenceBytes},
		{"batches.json", m.Batches, maxBundleBatchesBytes},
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
		if (row.correction != nil) != decision.Corrected || (row.correction != nil && (!slices.Equal(decision.Pages, row.correction.choice.decision.Pages) || decision.PagesSHA256 != row.correction.choice.decision.PagesSHA256)) {
			return errors.New("sealed OCR selection differs from capture")
		}
	}
	return nil
}
