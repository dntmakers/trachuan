package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

type verifiedAgentState struct {
	handoff          agentHandoff
	identityVerified bool
	batchesVerified  bool
	committed        bool
	manifest         []byte
}

type agentHandoff struct {
	SchemaVersion        int     `json:"schema_version"`
	RunID                string  `json:"run_id"`
	Operation            string  `json:"operation"`
	Code                 string  `json:"code"`
	Version              string  `json:"version"`
	BatchPageCounts      []int   `json:"batch_page_counts"`
	InputManifestSHA256  string  `json:"input_manifest_sha256"`
	OutputKey            *string `json:"output_key"`
	OutputManifestSHA256 *string `json:"output_manifest_sha256"`
	Verdict              *string `json:"verdict"`
	FindingCount         *int    `json:"finding_count"`
	DroppedEqual         *int    `json:"dropped_equal"`
	FailedBatches        []int   `json:"failed_batches"`
}

func newAgentHandoff(batches agentBatches) (agentHandoff, error) {
	operation, input, err := agentBatchesOperation(batches)
	if err != nil || !validHex(batches.RunID, 32) || batches.Code == "" || batches.Version == "" || len(batches.Batches) == 0 {
		return agentHandoff{}, errors.New("invalid handoff identity")
	}
	h := agentHandoff{SchemaVersion: 1, RunID: batches.RunID, Operation: operation, Code: batches.Code, Version: batches.Version, InputManifestSHA256: input, BatchPageCounts: []int{}, FailedBatches: []int{}}
	for _, batch := range batches.Batches {
		h.BatchPageCounts = append(h.BatchPageCounts, len(batch.Pages))
	}
	return h, nil
}

func encodeAgentHandoff(batches agentBatches) ([]byte, error) {
	h, err := newAgentHandoff(batches)
	if err != nil {
		return nil, err
	}
	return json.Marshal(h)
}

func readAgentHandoff(work, run, code, version string) (agentHandoff, error) {
	var h agentHandoff
	path := filepath.Join(work, "ocr", "agent", run)
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return h, err
	}
	defer func() { _ = dir.Close() }()
	data, err := readPrivateAt(dir, "handoff.json", 1024*1024)
	if err != nil {
		return h, err
	}
	b, err := readPrivateAt(dir, "batches.json", maxBundleBatchesBytes)
	if err != nil {
		return h, err
	}
	var batches agentBatches
	if err = json.Unmarshal(b, &batches); err != nil {
		return h, err
	}
	expected, err := encodeAgentHandoff(batches)
	if err != nil || !bytes.Equal(data, expected) {
		return h, errors.New("invalid agent handoff")
	}
	if err = json.Unmarshal(data, &h); err != nil {
		return h, err
	}
	if h.RunID != run || h.Code != code || h.Version != version {
		return agentHandoff{}, errors.New("agent handoff identity mismatch")
	}
	if err = verifyDirectoryIdentity(path, dir); err != nil {
		return agentHandoff{}, err
	}
	return h, nil
}

func prepareAgentHandoff(l *ledger, h agentHandoff) error {
	seq, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	path, err := seq.ensureChildDirectory(filepath.Join(l.work, "ocr"), "handoff-results")
	if err != nil {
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
	for _, name := range names {
		if strings.HasPrefix(name, ".ocr-state-") && validHex(strings.TrimPrefix(name, ".ocr-state-"), 32) {
			if err = seq.removePageTemporary(dir, name); err != nil {
				return err
			}
			var st unix.Stat_t
			if e := unix.Fstatat(int(dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(e, unix.ENOENT) {
				return errors.New("invalid handoff temporary file")
			}
		}
	}
	if err = verifyDirectoryIdentity(path, dir); err != nil {
		return err
	}
	if err = l.lock.verify(); err != nil {
		return err
	}
	name := h.RunID + ".json"
	existing, readErr := readPrivateAt(dir, name, 1024*1024)
	if readErr != nil && !errors.Is(readErr, unix.ENOENT) {
		return readErr
	}
	if readErr == nil {
		return validateAgentHandoffOutcome(existing, h)
	}
	return nil
}

func validateAgentHandoffOutcome(existing []byte, h agentHandoff) error {
	var previous agentHandoff
	if json.Unmarshal(existing, &previous) != nil {
		return errors.New("invalid existing handoff result")
	}
	canonical, err := json.Marshal(previous)
	if err != nil || !bytes.Equal(canonical, existing) || previous.SchemaVersion != 1 || previous.RunID != h.RunID || previous.Operation != h.Operation || previous.Code != h.Code || previous.Version != h.Version || previous.InputManifestSHA256 != h.InputManifestSHA256 || !slices.Equal(previous.BatchPageCounts, h.BatchPageCounts) || !validHandoffOutputs(previous) {
		return errors.New("invalid existing handoff result")
	}
	return nil
}

func rejectAgentHandoffOutcome(l *ledger, h agentHandoff) error {
	path := filepath.Join(l.work, "ocr", "handoff-results")
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	data, err := readPrivateAt(dir, h.RunID+".json", 1024*1024)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = validateAgentHandoffOutcome(data, h); err != nil {
		return err
	}
	if err = verifyDirectoryIdentity(path, dir); err != nil {
		return err
	}
	return errors.New("agent run already has an outcome")
}

func writeAgentHandoff(l *ledger, state *verifiedAgentState) error {
	if state == nil || !state.identityVerified {
		return errors.New("unverified handoff")
	}
	h := state.handoff
	if err := prepareAgentHandoff(l, h); err != nil {
		return err
	}
	data, err := json.Marshal(h)
	if err != nil || len(data) > 1024*1024 {
		return errors.New("invalid handoff result")
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	return seq.publishState(filepath.Join(l.work, "ocr", "handoff-results", h.RunID+".json"), data, true)
}

func inspectHandoffDirectory(path string) error {
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil || len(names) > 100000 {
		return errors.New("invalid handoff directory")
	}
	for _, name := range names {
		if strings.HasPrefix(name, ".ocr-state-") && validHex(strings.TrimPrefix(name, ".ocr-state-"), 32) {
			if _, err = readPrivateAtAllowEmpty(dir, name, 1024*1024, true); err != nil {
				return err
			}
			continue
		}
		if len(name) != 37 || name[32:] != ".json" || !validHex(name[:32], 32) {
			return errors.New("invalid handoff name")
		}
		if _, err = readPrivateAt(dir, name, 1024*1024); err != nil {
			return err
		}
	}
	return verifyDirectoryIdentity(path, dir)
}

func validHandoffOutputs(h agentHandoff) bool {
	if h.OutputKey != nil && !validHex(*h.OutputKey, 64) || h.OutputManifestSHA256 != nil && !validHex(*h.OutputManifestSHA256, 64) {
		return false
	}
	if h.Verdict != nil && *h.Verdict != "clean" && *h.Verdict != "flagged" && *h.Verdict != "rejected" || h.FindingCount != nil && *h.FindingCount < 0 || h.DroppedEqual != nil && *h.DroppedEqual < 0 {
		return false
	}
	last := 0
	for _, batch := range h.FailedBatches {
		if batch <= last || batch > len(h.BatchPageCounts) {
			return false
		}
		last = batch
	}
	return true
}

func agentFailedBatches(err error) []int {
	var batches []int
	var collect func(error) bool
	collect = func(e error) bool {
		if batch, ok := e.(*AgentBatchError); ok {
			batches = append(batches, batch.Batch)
			return true
		}
		if many, ok := e.(interface{ Unwrap() []error }); ok {
			for _, child := range many.Unwrap() {
				if !collect(child) {
					return false
				}
			}
			return true
		}
		if one, ok := e.(interface{ Unwrap() error }); ok {
			return collect(one.Unwrap())
		}
		return false
	}
	if err == nil || !collect(err) {
		return nil
	}
	slices.Sort(batches)
	return slices.Compact(batches)
}
