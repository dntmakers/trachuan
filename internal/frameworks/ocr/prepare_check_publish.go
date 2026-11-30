package ocr

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type stagedCheckSource struct {
	work, visionKey, visionDigest, checkDigest, stage string
}

func (s stagedCheckSource) path(kind, digest string) (string, error) {
	if kind == "vision" && digest == s.visionDigest {
		return bundleLocation(s.work, "vision", s.visionKey)
	}
	if kind == "check" && digest == s.checkDigest {
		return s.stage, nil
	}
	return "", errors.New("invalid staged bundle location")
}

func buildCheckFiles(l *ledger, vision bundleContents, cap registry.OCRCap, key checkerKey, id string) (map[string][]byte, error) {
	if !validHex(id, 32) {
		return nil, errors.New("invalid checker attempt")
	}
	data, err := readOCRPrivateFile(filepath.Join(l.work, "ocr", "calls", id+".json"), 16*1024*1024)
	if err != nil {
		return nil, err
	}
	recipe, digest, err := encodeCheckerRecipe()
	termsID := claudeTermsID
	if err == nil && key.Recipe != digest {
		recipe, digest, err = encodeOpenAICheckerRecipe()
		termsID = openAITermsID
	}
	if err != nil || key.Recipe != digest {
		return nil, errors.New("invalid checker recipe")
	}
	prefix, err := evidencePrefix(l, map[string]bool{id: true}, "complete")
	if err != nil {
		return nil, err
	}
	ref := func(b []byte) fileReference { return fileReference{SHA256: hashLine(b), Size: int64(len(b))} }
	manifest := checkManifest{SchemaVersion: 1, Code: cap.Code, Version: cap.Version, PDFSHA256: cap.SourceSHA256, VisionManifestSHA256: hashLine(vision.Manifest), Recipe: ref(recipe), TermsID: termsID, TermsSHA256: key.Terms, Ledger: prefix, Evidence: ref(data)}
	manifestBytes, _, err := encodeCheckManifest(manifest)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"manifest.json": manifestBytes, "recipe.json": recipe, "check.json": data}, nil
}

func publishCheckFiles(l *ledger, sequence *ledgerSequence, visionKey, checkKey string, files map[string][]byte, terms map[string]registry.OCRTerms, replace bool) error {
	manifest, err := decodeCheckManifest(files["manifest.json"])
	if err != nil {
		return err
	}
	derivedKey, err := (checkerKey{VisionManifest: manifest.VisionManifestSHA256, Recipe: manifest.Recipe.SHA256, Terms: manifest.TermsSHA256}).digest()
	if err != nil || derivedKey != checkKey {
		return errors.New("checker publication key mismatch")
	}
	if _, err = proofPrefix(l, manifest.Ledger, "check", checkKey); err != nil {
		return err
	}
	verified, err := l.verifyStateRecords(l.head, len(l.records), l.head, uint64(len(l.records)-1))
	if err != nil {
		return err
	}
	visionDigest := manifest.VisionManifestSHA256
	checkDigest := hashLine(files["manifest.json"])
	return sequence.publishBundleWithStage("check", checkKey, files, func(stage string, held *os.File) error {
		source := stagedCheckSource{work: l.work, visionKey: visionKey, visionDigest: visionDigest, checkDigest: checkDigest, stage: stage}
		if _, proofErr := proofCheckFromSource(source, "vision", visionDigest, checkDigest, verified, liveApprovalReader(l.work), terms); proofErr != nil {
			return proofErr
		}
		if err = verifyDirectoryIdentity(stage, held); err != nil {
			return err
		}
		if replace {
			var random [16]byte
			if _, randomErr := rand.Read(random[:]); randomErr != nil {
				return randomErr
			}
			return sequence.retireBundle("check", checkKey, hex.EncodeToString(random[:]))
		}
		return nil
	})
}
