package fixture

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/sanitize"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

const (
	manifestLineLimit  = 6*((1<<20)+1) + (64 << 10)
	manifestLineCount  = 30
	manifestTotalLimit = manifestLineLimit * manifestLineCount
)

type manifestLine struct {
	Fixture            int                 `json:"fixture"`
	URL                string              `json:"url"`
	Attempt            string              `json:"attempt"`
	Retry              int                 `json:"retry"`
	Route              ledger.Route        `json:"route"`
	StartedAt          string              `json:"started_at"`
	ElapsedMS          int64               `json:"elapsed_ms"`
	Sent               bool                `json:"sent"`
	Status             int                 `json:"status"`
	Headers            map[string]string   `json:"headers"`
	WAFActions         []string            `json:"waf_actions"`
	MediaType          string              `json:"media_type,omitempty"`
	PauseReasons       []string            `json:"pause_reasons"`
	RetryAfterUntil    string              `json:"retry_after_until,omitempty"`
	EvidenceIncomplete bool                `json:"evidence_incomplete,omitempty"`
	LocationLengths    []int               `json:"location_lengths,omitempty"`
	WireBytes          int64               `json:"wire_bytes"`
	ExpandedBytes      int64               `json:"expanded_bytes"`
	Overrun            bool                `json:"overrun"`
	SHA256             string              `json:"sha256"`
	Size               int64               `json:"size"`
	Redactions         sanitize.Redactions `json:"redactions"`
	Outcome            string              `json:"outcome"`
}

func ReadManifest(r io.Reader) (map[int]Progress, error) {
	return readManifest(r, nil)
}

func ReadCaptureManifest(r io.Reader, id string, extra []string) (map[int]Progress, error) {
	if err := validateCandidateExtras(extra); err != nil {
		return nil, err
	}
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
	reader := bufio.NewReaderSize(r, manifestLineLimit+1)
	count, total := 0, 0
	for {
		line, err := reader.ReadSlice('\n')
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) == 0 {
				return result, nil
			}
			return nil, fmt.Errorf("read manifest: %w", err)
		}
		count++
		total += len(line)
		if len(line) > manifestLineLimit || count > manifestLineCount || total > manifestTotalLimit {
			return nil, errors.New("manifest too large")
		}
		fields, err := uniqueFields(line)
		if err != nil {
			return nil, fmt.Errorf("decode manifest: %w", err)
		}
		if err = validateOrdinaryEvidence(fields); err != nil {
			return nil, err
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
		case "recorded", "missing", "unsupported_media", "redirect", "unexpected_status":
			progress.Done = true
		case "denied", "failed", "invalid_body", "interrupted", "refused":
			progress.Done = false
		default:
			return nil, errors.New("invalid manifest outcome")
		}
		result[v.Fixture] = progress
	}
}
func writeManifestEvidence(w io.Writer, v manifestLine, headers http.Header) error {
	evidence := makeHeaderEvidence(headers)
	v.Headers = evidence.Headers
	v.WAFActions = evidence.WAFActions
	v.EvidenceIncomplete = evidence.Incomplete
	v.LocationLengths = evidence.LocationLengths
	return writeManifest(w, v)
}

func writeCaptureManifest(cfg Config, line manifestLine) error {
	if err := writeManifest(cfg.Manifest, line); err != nil {
		return errors.Join(err, cfg.Gate.Pause())
	}
	return nil
}

func validWAFActions(raw json.RawMessage) bool {
	var actions []string
	if len(raw) == 0 || json.Unmarshal(raw, &actions) != nil || actions == nil {
		return false
	}
	for _, action := range actions {
		if action != "challenge" && action != "captcha" && action != "redacted" {
			return false
		}
	}
	return true
}

func writeManifest(w io.Writer, v manifestLine) error {
	if v.WAFActions == nil {
		v.WAFActions = []string{}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	if len(data)+1 > manifestLineLimit {
		return errors.New("manifest line too large")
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
