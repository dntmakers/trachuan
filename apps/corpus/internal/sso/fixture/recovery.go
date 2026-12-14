package fixture

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

var ErrManifestIncomplete = errors.New("manifest_incomplete")
var ErrRecoveryWrite = errors.New("recovery manifest write failed")

type ObjectReader interface {
	Read(context.Context, sgcache.Ref) ([]byte, error)
}

type abandonedLine struct {
	Outcome   string       `json:"outcome"`
	Scope     string       `json:"scope"`
	Attempt   string       `json:"attempt"`
	Fixture   int          `json:"fixture"`
	Retry     int          `json:"retry"`
	Route     ledger.Route `json:"route"`
	StartedAt string       `json:"started_at"`
}

type recoveryRow struct {
	number, retry int
	row           ledger.SnapshotRow
	seen          bool
}

func ReconcileCapture(ctx context.Context, manifest *os.File, id string, extra []string, snapshot ledger.FixtureSnapshot, objects ObjectReader) (map[int]Progress, error) {
	progress, err := reconcileCapture(ctx, manifest, id, extra, snapshot, objects, false, func() error { return manifest.Sync() })
	if err != nil {
		return nil, errors.Join(ErrManifestIncomplete, err)
	}
	return progress, nil
}

func reconcileCapture(ctx context.Context, manifest *os.File, id string, extra []string, snapshot ledger.FixtureSnapshot, objects ObjectReader, enforcePolicy bool, syncManifest func() error) (map[int]Progress, error) {
	if manifest == nil || !snapshot.ReadComplete || snapshot.Scope != "fixture:"+id || snapshot.Blocked {
		return nil, errors.New("invalid scope or blocked budget")
	}
	if err := validateCandidateExtras(extra); err != nil {
		return nil, err
	}
	urls := append(Candidates(), extra...)
	if snapshot.Attempts != int64(len(snapshot.Rows)) || snapshot.Attempts > 30 || snapshot.ChargedBytes < 0 {
		return nil, errors.New("invalid budget snapshot")
	}
	if snapshot.Exists && (snapshot.MaxAttempts != 30 || snapshot.MaxBytes != 30*2*limit) {
		return nil, errors.New("invalid budget limits")
	}
	if !snapshot.Exists && (len(snapshot.Rows) != 0 || snapshot.Attempts != 0 || snapshot.ChargedBytes != 0) {
		return nil, errors.New("missing budget")
	}
	rows := make(map[string]*recoveryRow, len(snapshot.Rows))
	progress := make(map[int]Progress)
	var charge int64
	for _, entry := range snapshot.Rows {
		r := entry.Reservation
		matchN, matchRetry := 0, 0
		for n := range urls {
			for retry := range 2 {
				if r.ID == fmt.Sprintf("%s-f%02d-r%d", id, n+1, retry) {
					matchN = n + 1
					matchRetry = retry
				}
			}
		}
		if matchN == 0 || r.Scope != snapshot.Scope || r.RetryOrdinal != int32(matchRetry) || r.MaxBytes != 2*limit || r.StartedAt.IsZero() || r.StartedAt.Nanosecond()%1000 != 0 || rows[r.ID] != nil {
			return nil, errors.New("invalid reservation identity")
		}
		route, err := transport.Route(urls[matchN-1])
		if err != nil || r.Route != route || r.Purpose != recorderPurpose(route) {
			return nil, errors.New("invalid reservation route")
		}
		rows[r.ID] = &recoveryRow{number: matchN, retry: matchRetry, row: entry}
		p := progress[matchN]
		if matchRetry+1 > p.Attempts {
			p.Attempts = matchRetry + 1
		}
		progress[matchN] = p
		if entry.Completion == nil || entry.Completion.Overrun {
			charge += r.MaxBytes
		} else {
			charge += entry.Completion.WireBytes + entry.Completion.ExpandedBytes
		}
	}
	if charge != snapshot.ChargedBytes {
		return nil, errors.New("invalid budget charge")
	}
	for n, p := range progress {
		if p.Attempts == 2 && rows[fmt.Sprintf("%s-f%02d-r0", id, n)] == nil {
			return nil, errors.New("invalid reservation ordinal")
		}
	}
	info, err := manifest.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > int64(manifestTotalLimit) {
		return nil, errors.New("manifest too large")
	}
	if info.Size() > 0 {
		var last [1]byte
		if _, readErr := manifest.ReadAt(last[:], info.Size()-1); readErr != nil || last[0] != '\n' {
			return nil, errors.New("torn manifest")
		}
	}
	if _, err = manifest.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	defer func() { _, _ = manifest.Seek(0, io.SeekEnd) }()
	verified := make(map[string][]linkEvidence)
	policies := make(map[int]policyEvidence)
	scanner := bufio.NewScanner(manifest)
	scanner.Buffer(make([]byte, 4096), manifestLineLimit+1)
	count := 0
	for scanner.Scan() {
		count++
		if count > manifestLineCount || len(scanner.Bytes())+1 > manifestLineLimit {
			return nil, errors.New("manifest too large")
		}
		fields, parseErr := uniqueFields(scanner.Bytes())
		if parseErr != nil {
			return nil, parseErr
		}
		var attempt, outcome string
		if err = json.Unmarshal(fields["attempt"], &attempt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(fields["outcome"], &outcome); err != nil {
			return nil, err
		}
		record := rows[attempt]
		if record == nil || record.seen {
			return nil, errors.New("unknown or duplicate attempt")
		}
		if record.number > len(Candidates()) && !hasEarlierLink(verified[urls[record.number-1]], record) {
			return nil, errors.New("unproven extra reservation")
		}
		record.seen = true
		if outcome == "abandoned" {
			if record.row.Completion != nil || len(fields) != 7 {
				return nil, errors.New("invalid abandoned line")
			}
			expected := makeAbandoned(snapshot.Scope, record)
			for _, key := range []string{"outcome", "scope", "attempt", "fixture", "retry", "route", "started_at"} {
				if len(fields[key]) == 0 || bytes.Equal(fields[key], []byte("null")) {
					return nil, errors.New("incomplete abandoned line")
				}
			}
			var actual abandonedLine
			if err = json.Unmarshal(scanner.Bytes(), &actual); err != nil || actual != expected {
				return nil, errors.New("abandoned line mismatch")
			}
			continue
		}
		if record.row.Completion == nil {
			return nil, errors.New("ordinary line for open reservation")
		}
		if err = validateOrdinaryEvidence(fields); err != nil {
			return nil, err
		}
		var line manifestLine
		if err = json.Unmarshal(scanner.Bytes(), &line); err != nil {
			return nil, err
		}
		if err = verifyOrdinary(ctx, line, record, urls, objects); err != nil {
			return nil, err
		}
		if err = collectVerifiedRecoveryLinks(ctx, line, record, objects, verified); err != nil {
			return nil, err
		}
		if old, ok := policies[record.number]; !ok || record.retry > old.retry {
			policies[record.number] = policyEvidence{line: line, completion: record.row.Completion, retry: record.retry}
		}
		p := progress[record.number]
		switch line.Outcome {
		case "recorded", "missing", "unsupported_media", "redirect", "unexpected_status":
			p.Done = true
		}
		progress[record.number] = p
	}
	if err = scanner.Err(); err != nil {
		return nil, err
	}
	pending := make([]*recoveryRow, 0)
	for _, record := range rows {
		if record.row.Completion != nil && !record.seen {
			return nil, errors.New("finalized attempt missing manifest")
		}
		if record.row.Completion == nil && !record.seen {
			if record.number > len(Candidates()) && !hasEarlierLink(verified[urls[record.number-1]], record) {
				return nil, errors.New("unproven extra reservation")
			}
			pending = append(pending, record)
		}
	}
	var policyErr error
	if enforcePolicy {
		policyErr = validatePolicyProgress(progress, policies, rows)
	}
	sort.Slice(pending, func(i, j int) bool {
		if pending[i].number == pending[j].number {
			return pending[i].retry < pending[j].retry
		}
		return pending[i].number < pending[j].number
	})
	if _, err = manifest.Seek(0, io.SeekEnd); err != nil {
		return nil, err
	}
	for _, record := range pending {
		raw, marshalErr := json.Marshal(makeAbandoned(snapshot.Scope, record))
		if marshalErr != nil {
			return nil, marshalErr
		}
		raw = append(raw, '\n')
		n, writeErr := manifest.Write(raw)
		if writeErr != nil {
			return nil, errors.Join(ErrRecoveryWrite, writeErr)
		}
		if n != len(raw) {
			return nil, errors.Join(ErrRecoveryWrite, io.ErrShortWrite)
		}
		if err = syncManifest(); err != nil {
			return nil, errors.Join(ErrRecoveryWrite, err)
		}
	}
	if len(pending) == 0 {
		if err = syncManifest(); err != nil {
			return nil, errors.Join(ErrRecoveryWrite, err)
		}
	}
	if policyErr != nil {
		return nil, policyErr
	}
	return progress, nil
}

func makeAbandoned(scope string, r *recoveryRow) abandonedLine {
	return abandonedLine{Outcome: "abandoned", Scope: scope, Attempt: r.row.Reservation.ID, Fixture: r.number, Retry: r.retry, Route: r.row.Reservation.Route, StartedAt: r.row.Reservation.StartedAt.UTC().Format("2006-01-02T15:04:05.000000Z")}
}

func uniqueFields(raw []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, errors.New("invalid manifest object")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err = decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, errors.New("invalid manifest key")
		}
		if _, exists := fields[key]; exists {
			return nil, errors.New("duplicate manifest key")
		}
		var value json.RawMessage
		if err = decoder.Decode(&value); err != nil {
			return nil, err
		}
		fields[key] = value
	}
	token, err = decoder.Token()
	if err != nil || token != json.Delim('}') {
		return nil, errors.New("invalid manifest object")
	}
	if _, err = decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing manifest data")
	}
	return fields, nil
}

func verifyOrdinary(ctx context.Context, line manifestLine, r *recoveryRow, urls []string, objects ObjectReader) error {
	c := r.row.Completion
	started, err := time.Parse(time.RFC3339Nano, line.StartedAt)
	status := 0
	if c.Status != nil {
		status = int(*c.Status)
	}
	if err != nil || !started.Equal(r.row.Reservation.StartedAt) || line.Fixture != r.number || line.Retry != r.retry || line.URL != urls[r.number-1] || line.Attempt != r.row.Reservation.ID || line.Route != r.row.Reservation.Route || line.Sent != c.Sent || line.Status != status || line.ElapsedMS != c.Elapsed.Milliseconds() || line.WireBytes != c.WireBytes || line.ExpandedBytes != c.ExpandedBytes || line.Overrun != c.Overrun {
		return errors.New("manifest ledger mismatch")
	}
	if (len(line.PauseReasons) != 0) != c.Paused {
		return errors.New("manifest pause mismatch")
	}
	if !matchingOutcome(line.Outcome, c) {
		return errors.New("manifest outcome mismatch")
	}
	retained := line.Outcome == "recorded" || line.Outcome == "missing"
	if !retained {
		if line.SHA256 != "" || line.Size != 0 {
			return errors.New("unexpected object reference")
		}
		return nil
	}
	if line.SHA256 == "" || objects == nil {
		return errors.New("invalid object reference")
	}
	if _, err = objects.Read(ctx, sgcache.Ref{SHA256: line.SHA256, Size: line.Size}); err != nil {
		return fmt.Errorf("verify object: %w", err)
	}
	return nil
}

func matchingOutcome(name string, c *ledger.Completion) bool {
	status := 0
	if c.Status != nil {
		status = int(*c.Status)
		if !c.Sent || status < 200 || status > 599 {
			return false
		}
	}
	if status == 401 || status == 403 || status == 429 {
		return name == "denied" && c.Sent && c.Outcome == ledger.OutcomeDenied && c.Paused
	}
	if c.Overrun {
		return c.Paused && ((name == "denied" && c.Outcome == ledger.OutcomeDenied) || (name == "invalid_body" && c.Outcome == ledger.OutcomeFailure))
	}
	switch name {
	case "recorded":
		return c.Sent && status == 200 && c.Outcome == ledger.OutcomeSuccess
	case "missing":
		return c.Sent && (status == 404 || status == 410) && c.Outcome == ledger.OutcomeFailure
	case "unsupported_media":
		return c.Sent && ((status == 200 && c.Outcome == ledger.OutcomeSuccess) || ((status == 404 || status == 410) && c.Outcome == ledger.OutcomeFailure))
	case "redirect":
		return c.Sent && status >= 300 && status <= 399 && c.Outcome == ledger.OutcomeFailure
	case "unexpected_status":
		return c.Sent && status >= 200 && status < 500 && status != 200 && status != 401 && status != 403 && status != 404 && status != 410 && status != 429 && (status < 300 || status > 399) && c.Outcome == ledger.OutcomeFailure
	case "denied":
		return c.Sent && c.Paused && c.Outcome == ledger.OutcomeDenied
	case "invalid_body":
		return c.Sent && (status == 200 || status == 404 || status == 410) && c.Paused && c.Outcome == ledger.OutcomeFailure
	case "refused":
		return c.Paused && ((!c.Sent && c.Outcome == ledger.OutcomeRefused) || (c.Sent && c.Outcome == ledger.OutcomeFailure))
	case "interrupted":
		return (!c.Sent && c.Outcome == ledger.OutcomeRefused) || (c.Sent && c.Outcome == ledger.OutcomeInterrupted)
	case "failed":
		validStatus := status == 0 || status == 200 || status == 404 || status == 410 || status >= 500 && status <= 599
		return validStatus && ((!c.Sent && c.Outcome == ledger.OutcomeRefused) || (c.Sent && c.Outcome == ledger.OutcomeFailure))
	default:
		return false
	}
}
