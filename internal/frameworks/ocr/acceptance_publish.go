package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
)

const maxAcceptanceDecisionBytes = 64 * 1024
const acceptancePages = "resolved-pages.jsonl"

func acceptanceStageShape() stageShape {
	return stageShape{dirs: map[string]bool{}, files: map[string]bool{"decision.json": true, acceptancePages: true}, limits: map[string]int64{"decision.json": maxAcceptanceDecisionBytes, acceptancePages: int64(maxPages) * maxPageRowBytes}}
}

func publishAcceptance(l *ledger, run string, decision []byte, reading *acceptanceReading) (bool, error) {
	var d acceptanceDecision
	if json.Unmarshal(decision, &d) != nil || l == nil || !validHex(run, 32) || (reading == nil) != (d.PagesSHA256 == nil) || (reading != nil && *d.PagesSHA256 != reading.ref.SHA256) {
		return false, errors.New("invalid acceptance publication")
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		return false, err
	}
	if err = l.verifyState(l.head, len(l.records), l.head, uint64(len(l.records)-1)); err != nil {
		return false, err
	}
	parent, err := seq.ensureChildDirectory(filepath.Join(l.work, "ocr"), "acceptance")
	if err != nil {
		return false, err
	}
	files := map[string][]byte{"decision.json": decision}
	var export *exportStage
	if reading != nil {
		rows := reading.rows
		files[acceptancePages] = nil
		export = &exportStage{references: map[string]fileReference{acceptancePages: reading.ref}, streams: []exportStream{{name: acceptancePages, write: func(w io.Writer) error {
			_, e := writeBundlePages(w, rows)
			return e
		}}}}
	}
	return seq.publishBundleRenamed(parent, "acceptance", run, files, nil, export)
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
		expected[acceptancePages] = true
		if err = verifyAcceptancePages(dir, *d.PagesSHA256); err != nil {
			return d, err
		}
	}
	if err = bundleEntries(dir, expected); err != nil {
		return d, err
	}
	return d, verifyDirectoryIdentity(path, dir)
}

func verifyAcceptancePages(dir *os.File, digest string) error {
	file, err := openPrivateAt(dir, acceptancePages)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	_ = file.Close()
	if err != nil {
		return err
	}
	var invalid error
	err = verifyBundleMember(dir, acceptancePages, fileReference{SHA256: digest, Size: info.Size()}, acceptanceStageShape().limits[acceptancePages], func(r io.Reader) error {
		pages := 0
		invalid = scanBundlePages(r, func(bundlePage) error {
			if pages++; pages > maxPages {
				return errors.New("too many resolved pages")
			}
			return nil
		})
		return invalid
	})
	if err != nil && invalid == nil {
		return fmt.Errorf("resolved reading digest mismatch: %w", err)
	}
	return err
}
