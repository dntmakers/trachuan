package ocrcheck

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"danny.vn/trachuan/apps/corpus/internal/store"
	"golang.org/x/sys/unix"
)

const captureProbeBytes = 64 << 20

func (d *Database) requireNoVersion2Evidence(ctx context.Context) ([]string, error) {
	present, err := store.New(d.pool).OCRCheckBatchJournalExists(ctx)
	if err != nil {
		return nil, fmt.Errorf("read OCR batch journal: %w", err)
	}
	if present {
		return nil, gateMissing("the OCR batch journal holds version-2 records")
	}
	dir := filepath.Join(d.root, batchCaptureDir)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.IsDir() {
		return []string{"OCR capture directory needs repair before enabling: unreadable"}, nil
	}
	var notices []string
	if !privateInfo(info) {
		notices = append(notices, "OCR capture directory needs repair before enabling: not_private")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return append(notices, "OCR capture directory needs repair before enabling: unreadable"), nil
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !validAccountFingerprint(id) {
			continue
		}
		versioned, reason := probeCaptureVersion(dir, e)
		if versioned {
			return notices, gateMissing(fmt.Sprintf("OCR capture %s carries a format version", id))
		}
		if reason != "" {
			notices = append(notices, fmt.Sprintf("OCR capture %s needs repair before enabling: %s", id, reason))
		}
	}
	return notices, nil
}

func probeCaptureVersion(dir string, e os.DirEntry) (bool, string) {
	if !e.Type().IsRegular() {
		return false, "not_regular"
	}
	f, err := os.OpenFile(filepath.Join(dir, e.Name()), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return false, "unreadable"
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false, "not_regular"
	}
	versioned, err := versionToken(bufio.NewReader(io.LimitReader(f, captureProbeBytes)))
	switch {
	case versioned:
		return true, ""
	case err != nil:
		return false, "malformed"
	case !privateInfo(info):
		return false, "not_private"
	}
	return false, ""
}

func versionToken(r io.Reader) (bool, error) {
	dec := json.NewDecoder(r)
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return false, errors.Join(errors.New("capture is not a JSON object"), err)
	}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return false, err
		}
		if key, ok := token.(string); ok && strings.EqualFold(key, "format_version") {
			return true, nil
		}
		if err = skipValue(dec); err != nil {
			return false, err
		}
	}
	_, err := dec.Token()
	return false, err
}

func skipValue(dec *json.Decoder) error {
	depth := 0
	for {
		token, err := dec.Token()
		if err != nil {
			return err
		}
		switch token {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}

func privateInfo(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().Perm()&0077 == 0 && int(st.Uid) == os.Geteuid()
}
