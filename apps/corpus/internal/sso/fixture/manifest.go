package fixture

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/sanitize"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type manifestLine struct {
	Fixture       int                 `json:"fixture"`
	URL           string              `json:"url"`
	Attempt       string              `json:"attempt"`
	Retry         int                 `json:"retry"`
	Route         ledger.Route        `json:"route"`
	StartedAt     string              `json:"started_at"`
	ElapsedMS     int64               `json:"elapsed_ms"`
	Sent          bool                `json:"sent"`
	Status        int                 `json:"status"`
	Headers       map[string]string   `json:"headers"`
	WireBytes     int64               `json:"wire_bytes"`
	ExpandedBytes int64               `json:"expanded_bytes"`
	SHA256        string              `json:"sha256"`
	Size          int64               `json:"size"`
	Redactions    sanitize.Redactions `json:"redactions"`
	Outcome       string              `json:"outcome"`
}

func ReadManifest(r io.Reader) (map[int]Progress, error) {
	return readManifest(r, nil)
}

func ReadCaptureManifest(r io.Reader, id string, extra []string) (map[int]Progress, error) {
	urls := append(Candidates(), extra...)
	return readManifest(r, func(v manifestLine) error {
		if v.Fixture < 1 || v.Fixture > len(urls) || v.Retry < 0 || v.Retry > 1 || v.URL != urls[v.Fixture-1] || v.Attempt != fmt.Sprintf("%s-f%02d-r%d", id, v.Fixture, v.Retry) {
			return errors.New("manifest capture identity mismatch")
		}
		route, err := transport.Route(v.URL)
		if err != nil || route != v.Route {
			return errors.New("manifest route mismatch")
		}
		return nil
	})
}

func readManifest(r io.Reader, validate func(manifestLine) error) (map[int]Progress, error) {
	result := make(map[int]Progress)
	reader := bufio.NewReaderSize(r, 131073)
	for {
		line, err := reader.ReadSlice('\n')
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) == 0 {
				return result, nil
			}
			return nil, fmt.Errorf("read manifest: %w", err)
		}
		if len(line) > 131072 {
			return nil, errors.New("manifest line too large")
		}
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(line, &fields); err != nil {
			return nil, fmt.Errorf("decode manifest: %w", err)
		}
		for _, key := range []string{"fixture", "url", "attempt", "retry", "route", "started_at", "elapsed_ms", "sent", "status", "headers", "wire_bytes", "expanded_bytes", "sha256", "size", "redactions", "outcome"} {
			if _, ok := fields[key]; !ok {
				return nil, errors.New("incomplete manifest line")
			}
		}
		var v manifestLine
		if err = json.Unmarshal(line, &v); err != nil {
			return nil, fmt.Errorf("decode manifest: %w", err)
		}
		if v.Fixture < 1 || v.Fixture > 30 {
			return nil, errors.New("invalid manifest fixture")
		}
		if validate != nil {
			if err = validate(v); err != nil {
				return nil, err
			}
		}
		progress := result[v.Fixture]
		progress.Attempts++
		if progress.Attempts > 2 {
			return nil, errors.New("too many fixture attempts")
		}
		switch v.Outcome {
		case "recorded", "missing", "unsupported_media":
			progress.Done = true
		case "redirect", "denied", "failed", "unexpected_status", "invalid_body", "interrupted":
			progress.Done = false
		default:
			return nil, errors.New("invalid manifest outcome")
		}
		result[v.Fixture] = progress
	}
}
func writeManifest(w io.Writer, v manifestLine) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	data = append(data, '\n')
	n, err := w.Write(data)
	if err != nil {
		return fmt.Errorf("write manifest: %w", err)
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	if f, ok := w.(interface{ Flush() error }); ok {
		if err := f.Flush(); err != nil {
			return fmt.Errorf("flush manifest: %w", err)
		}
	}
	if s, ok := w.(interface{ Sync() error }); ok {
		if err := s.Sync(); err != nil {
			return fmt.Errorf("sync manifest: %w", err)
		}
	}
	return nil
}
