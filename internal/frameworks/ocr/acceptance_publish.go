package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
)

const maxAcceptanceDecisionBytes = 64 * 1024

func acceptanceStageShape() stageShape {
	return stageShape{dirs: map[string]bool{}, files: map[string]bool{"decision.json": true, "resolved-pages.jsonl": true}, limits: map[string]int64{"decision.json": maxAcceptanceDecisionBytes, "resolved-pages.jsonl": int64(maxPages) * 6_001_024}}
}

func publishAcceptance(l *ledger, run string, decision, pages []byte, expected string) error {
	if l == nil || !validHex(run, 32) || (pages == nil) != (expected == "") {
		return errors.New("invalid acceptance publication")
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	if err = l.verifyState(l.head, len(l.records), l.head, uint64(len(l.records)-1)); err != nil {
		return err
	}
	parent, err := seq.ensureChildDirectory(filepath.Join(l.work, "ocr"), "acceptance")
	if err != nil {
		return err
	}
	files := map[string][]byte{"decision.json": decision}
	if pages != nil {
		files["resolved-pages.jsonl"] = pages
	}
	return seq.publishBundleInParent(parent, "acceptance", run, files, func(_ string, stage *os.File) error {
		if pages == nil {
			return nil
		}
		staged, e := readPrivateAt(stage, "resolved-pages.jsonl", acceptanceStageShape().limits["resolved-pages.jsonl"])
		if e != nil {
			return e
		}
		if hashLine(staged) != expected {
			return errors.New("resolved reading digest mismatch")
		}
		return nil
	})
}

func readAcceptanceDirectory(path string) (acceptanceDecision, error) {
	var d acceptanceDecision
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return d, err
	}
	defer func() { _ = dir.Close() }()
	data, err := readPrivateAt(dir, "decision.json", maxAcceptanceDecisionBytes)
	if err != nil {
		return d, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if !validBundleJSON(data) || decoder.Decode(&d) != nil {
		return d, errors.New("invalid acceptance decision")
	}
	canonical, err := encodeAcceptanceDecision(d)
	if err != nil || !bytes.Equal(canonical, data) || d.SchemaVersion != 1 || d.Admitted != (d.PagesSHA256 != nil) {
		return d, errors.New("noncanonical acceptance decision")
	}
	expected := map[string]bool{"decision.json": true}
	if d.Admitted {
		expected["resolved-pages.jsonl"] = true
		pages, e := readPrivateAt(dir, "resolved-pages.jsonl", acceptanceStageShape().limits["resolved-pages.jsonl"])
		if e != nil {
			return d, e
		}
		if _, e = decodeBundlePages(pages); e != nil || hashLine(pages) != *d.PagesSHA256 {
			return d, errors.New("invalid resolved reading")
		}
	}
	if err = bundleEntries(dir, expected); err != nil {
		return d, err
	}
	return d, verifyDirectoryIdentity(path, dir)
}
