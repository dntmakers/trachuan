package releasechange

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/internal/releasechanges"
)

type VerifiedPredecessorFindings = VerifiedFindingPredecessor

type knowledgeStaleRecord struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	TargetKey   string          `json:"target_key"`
	Outcome     string          `json:"outcome"`
	Reason      *string         `json:"reason"`
	Observation json.RawMessage `json:"observation"`
}

func decodeKnowledgeRecords(data []byte) ([]knowledgeStaleRecord, error) {
	if err := PreflightOptInProofJSON(data); err != nil {
		return nil, err
	}
	wrapped := append([]byte(`{"records":`), data...)
	wrapped = append(wrapped, '}')
	if _, err := releasechanges.CanonicalPayload(wrapped); err != nil {
		return nil, fmt.Errorf("invalid knowledge records: %w", err)
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, fmt.Errorf("missing knowledge records")
	}
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil || len(raws) > 20000 {
		return nil, fmt.Errorf("invalid knowledge records")
	}
	records := make([]knowledgeStaleRecord, 0, len(raws))
	for _, raw := range raws {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 6 {
			return nil, fmt.Errorf("invalid knowledge record fields")
		}
		for _, key := range []string{"id", "kind", "target_key", "outcome", "reason", "observation"} {
			if _, ok := fields[key]; !ok {
				return nil, fmt.Errorf("missing knowledge record field")
			}
		}
		var record knowledgeStaleRecord
		if err := StrictDecode(raw, &record); err != nil {
			return nil, fmt.Errorf("invalid knowledge record: %w", err)
		}
		records = append(records, record)
	}
	return records, nil
}

func coverageFindingKeys(keys []string) (map[string]bool, error) {
	if keys == nil || !slices.IsSorted(keys) {
		return nil, fmt.Errorf("invalid finding accounting list")
	}
	found := make(map[string]bool, len(keys))
	for _, key := range keys {
		if !validFindingHash(key) || found[key] {
			return nil, fmt.Errorf("invalid finding accounting key")
		}
		found[key] = true
	}
	return found, nil
}

func VerifyKnowledgeStaleCoverage(recordsData []byte, findings FindingsFile, previous VerifiedPredecessorFindings) error {
	records, err := decodeKnowledgeRecords(recordsData)
	if err != nil {
		return err
	}
	if previous.Findings == nil {
		return fmt.Errorf("verified predecessor findings required")
	}
	if findings.Schema != 3 || findings.GapPolicy == nil || findings.GapPolicy.Validate() != nil || len(findings.GapPolicy.Migrations) != 1 || findings.StageGaps == nil || findings.Findings == nil {
		return fmt.Errorf("invalid schema 3 gap proof")
	}
	mode := findings.GapPolicy.Migrations[0].Mode
	severity := detector.Review
	if mode == "enforce" {
		severity = detector.Blocking
	}
	if err = validateStageGaps(findings.StageGaps, *findings.GapPolicy); err != nil {
		return err
	}
	gaps := map[string]StageGap{}
	for _, row := range findings.StageGaps {
		for _, field := range []string{row.Stage, row.ItemKey, row.Kind, row.Detail} {
			if !utf8.ValidString(field) {
				return fmt.Errorf("invalid gap Unicode")
			}
		}
		if row.Kind != "knowledge_stale" {
			continue
		}
		if row.Stage != "build" || row.FindingKey == nil || !validFindingHash(*row.FindingKey) {
			return fmt.Errorf("invalid migrated gap")
		}
		if _, exists := gaps[*row.FindingKey]; exists {
			return fmt.Errorf("duplicate migrated gap key")
		}
		gaps[*row.FindingKey] = row
	}
	migrated := map[string]Finding{}
	currentKeys := map[string]bool{}
	for _, finding := range findings.Findings {
		if !validFindingHash(finding.Key) || currentKeys[finding.Key] {
			return fmt.Errorf("duplicate finding key")
		}
		currentKeys[finding.Key] = true
		if finding.Detector == "knowledge_stale" {
			migrated[finding.Key] = finding
		}
	}
	gone, err := coverageFindingKeys(findings.Gone)
	if err != nil {
		return err
	}
	carried, err := coverageFindingKeys(findings.Carried)
	if err != nil {
		return err
	}
	for key := range gone {
		if carried[key] {
			return fmt.Errorf("gone finding cannot be carried")
		}
	}
	observed := map[string]bool{}
	priorKeys := map[string]bool{}
	priorMigrated := map[string]bool{}
	for _, finding := range previous.Findings {
		if !validFindingHash(finding.Key) || priorKeys[finding.Key] {
			return fmt.Errorf("duplicate predecessor finding")
		}
		priorKeys[finding.Key] = true
		if finding.Detector != "knowledge_stale" {
			continue
		}
		if finding.Subject.Type != detector.SubjectStageItem || len(finding.Subject.Fields) != 2 || finding.Subject.Fields[0] != "build" || !observationDocumentKey(finding.Subject.Fields[1]) || finding.Semantics != 2 || finding.Carried || finding.Discriminator == "" || !utf8.ValidString(finding.Discriminator) || strings.ContainsRune(finding.Discriminator, 0) || !validFindingHash(finding.Fingerprint) {
			return fmt.Errorf("invalid migrated predecessor finding")
		}
		key, keyErr := observationHashValue([]any{"knowledge_stale", "stage_item", finding.Subject.Fields, finding.Discriminator})
		if keyErr != nil || key != finding.Key {
			return fmt.Errorf("invalid migrated predecessor key")
		}
		priorMigrated[finding.Key] = true
		observed[finding.Subject.Fields[1]] = true
	}
	for key := range migrated {
		if carried[key] || gone[key] {
			return fmt.Errorf("current migrated finding cannot be carried or gone")
		}
	}
	for key := range priorMigrated {
		_, current := migrated[key]
		if carried[key] || (!current) != gone[key] {
			return fmt.Errorf("predecessor migrated finding not accounted as gone")
		}
	}
	expected := map[string]bool{}
	lastID := ""
	for _, record := range records {
		if !observationID.MatchString(record.ID) || record.ID <= lastID || (record.Kind != "relation" && record.Kind != "provision_effect") || !observationDocumentKey(record.TargetKey) {
			return fmt.Errorf("invalid knowledge report record")
		}
		lastID = record.ID
		observed[record.TargetKey] = true
		if record.Outcome == "applied" || record.Outcome == "redundant" {
			if record.Reason != nil || !bytes.Equal(bytes.TrimSpace(record.Observation), []byte("null")) {
				return fmt.Errorf("non-stale record has observation")
			}
			continue
		}
		if record.Outcome != "stale" || record.Reason == nil {
			return fmt.Errorf("invalid stale record")
		}
		var observation map[string]json.RawMessage
		if err = json.Unmarshal(record.Observation, &observation); err != nil || len(observation) != 2 || observation["entry"] == nil || observation["state"] == nil {
			return fmt.Errorf("invalid stale observation")
		}
		entry, _, entryErr := validatedObservation(observation["entry"], observation["state"])
		if entryErr != nil {
			return entryErr
		}
		if entry[0] != record.ID || entry[1] != record.Kind || entry[2] != record.TargetKey {
			return fmt.Errorf("stale entry identity differs from report")
		}
		row := []string{"build", record.TargetKey, "knowledge_stale", record.ID + ":" + *record.Reason}
		key, fingerprint, hashErr := KnowledgeStaleHashes(observation["entry"], observation["state"], row)
		if hashErr != nil {
			return hashErr
		}
		gap, ok := gaps[key]
		if expected[key] || !ok || gap.Stage != row[0] || gap.ItemKey != row[1] || gap.Kind != row[2] || gap.Detail != row[3] {
			return fmt.Errorf("stale report and gap differ")
		}
		finding, ok := migrated[key]
		if !ok || finding.Subject.Type != "stage_item" || len(finding.Subject.Fields) != 2 || finding.Subject.Fields[0] != row[0] || finding.Subject.Fields[1] != row[1] || finding.Discriminator != row[3] || finding.Fingerprint != fingerprint || finding.Semantics != 2 || finding.Severity != severity || finding.Carried || (finding.Status != "open" && finding.Status != "accepted") {
			return fmt.Errorf("stale report and finding differ")
		}
		expected[key] = true
	}
	if len(gaps) != len(expected) || len(migrated) != len(expected) {
		return fmt.Errorf("stale report, gaps and findings are not a bijection")
	}
	counts, ok := findings.Detectors["knowledge_stale"]
	if !ok || !counts.Complete || counts.Severity != severity || counts.Observed != len(observed) || counts.NotObservable != 0 || counts.Excluded != 0 {
		return fmt.Errorf("invalid migrated detector coverage")
	}
	return nil
}
