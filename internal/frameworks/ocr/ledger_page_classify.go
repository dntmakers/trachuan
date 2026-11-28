package ocr

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
)

func classifyPageFiles(work string, attempts map[string]ledgerAttempt, damaged, files map[string]bool) error {
	path := filepath.Join(work, "ocr", "pages")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return err
	}
	if len(names) > 100_000 {
		return errors.New("invalid OCR page directory")
	}
	anchors := map[string]string{}
	for id, attempt := range attempts {
		if attempt.pageEvidence == "" {
			continue
		}
		if prior := anchors[attempt.pageEvidence]; prior != "" && prior != id {
			return errors.New("ambiguous OCR page anchor")
		}
		anchors[attempt.pageEvidence] = id
	}
	for _, name := range names {
		if strings.HasPrefix(name, ".ocr-state-") {
			continue
		}
		digest := strings.TrimSuffix(name, ".json")
		id := ""
		if digest != name && validHex(digest, 64) {
			id = anchors[digest]
		}
		if id != "" {
			files[id] = true
			attempt := attempts[id]
			if !attempt.superseded {
				if _, err := readPage(work, digest, attempt.record); err != nil {
					damaged[id] = true
				}
			}
			continue
		}
		data, err := readOCRPrivateFile(filepath.Join(path, name), 50_000_000)
		if err != nil {
			return errors.New("unidentified OCR page")
		}
		var page pageReading
		if json.Unmarshal(data, &page) != nil {
			return errors.New("unidentified OCR page")
		}
		attempt, ok := attempts[page.Attempt]
		if !ok || attempt.record.Kind != "vision" {
			return errors.New("unidentified OCR page")
		}
		files[page.Attempt] = true
		if !attempt.superseded {
			damaged[page.Attempt] = true
		}
	}
	return nil
}
