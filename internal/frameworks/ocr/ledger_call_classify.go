package ocr

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
)

func classifyCallFiles(work string, attempts map[string]ledgerAttempt, damaged, files map[string]bool) error {
	path := filepath.Join(work, "ocr", "calls")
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
	if err != nil || len(names) > 100_000 {
		return errors.New("invalid checker evidence directory")
	}
	for _, name := range names {
		if strings.HasPrefix(name, ".ocr-state-") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		attempt, ok := attempts[id]
		if id != name && validHex(id, 32) && ok && (attempt.record.Kind == "claude" || attempt.record.Kind == "openai") {
			files[id] = true
			continue
		}
		data, err := readOCRPrivateFile(filepath.Join(path, name), 16*1024*1024)
		if err != nil {
			return errors.New("unidentified checker evidence")
		}
		var fields map[string]json.RawMessage
		var owner string
		if json.Unmarshal(data, &fields) != nil || json.Unmarshal(fields["attempt"], &owner) != nil {
			return errors.New("unidentified checker evidence")
		}
		attempt, ok = attempts[owner]
		if !ok || (attempt.record.Kind != "claude" && attempt.record.Kind != "openai") {
			return errors.New("unidentified checker evidence")
		}
		files[owner] = true
		if !attempt.superseded {
			damaged[owner] = true
		}
	}
	return nil
}
