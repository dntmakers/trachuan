package evidence

import (
	"bytes"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/stage/eval"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/internal/releasechanges"
)

type schema3Record struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	TargetKey   string  `json:"target_key"`
	Outcome     string  `json:"outcome"`
	Reason      *string `json:"reason"`
	Observation *struct {
		Entry json.RawMessage `json:"entry"`
		State json.RawMessage `json:"state"`
	} `json:"observation"`
}

type schema3Report struct {
	Schema          int               `json:"schema"`
	Country         string            `json:"country"`
	Rel             string            `json:"rel"`
	KnowledgeSHA256 string            `json:"knowledge_sha256"`
	Records         json.RawMessage   `json:"records"`
	Decisions       []json.RawMessage `json:"decisions"`
}

func exactSchema3Fields(data []byte, keys ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || len(fields) != len(keys) {
		return fmt.Errorf("invalid schema 3 object fields")
	}
	for _, key := range keys {
		value, ok := fields[key]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("missing schema 3 field %s", key)
		}
	}
	return nil
}

func parseSchema3Report(in schema3Input) (json.RawMessage, []schema3Record, []ReviewDecision, error) {
	empty := json.RawMessage("[]")
	if in.Profile.KnowledgeSHA256 == "none" {
		if in.KnowledgeReport != nil || in.Profile.KnowledgeReportSHA256 != "none" {
			return nil, nil, nil, fmt.Errorf("unexpected knowledge report")
		}
		return empty, []schema3Record{}, []ReviewDecision{}, nil
	}
	if len(in.KnowledgeReport) == 0 || len(in.KnowledgeReport) > 16*1024*1024 || bareSHA256(in.KnowledgeReport) != in.Profile.KnowledgeReportSHA256 {
		return nil, nil, nil, fmt.Errorf("knowledge report digest differs")
	}
	if err := releasechange.PreflightOptInProofJSON(in.KnowledgeReport); err != nil {
		return nil, nil, nil, err
	}
	if _, err := releasechanges.CanonicalPayload(in.KnowledgeReport); err != nil {
		return nil, nil, nil, fmt.Errorf("invalid knowledge report JSON: %w", err)
	}
	if err := exactSchema3Fields(in.KnowledgeReport, "schema", "country", "rel", "knowledge_sha256", "records", "decisions"); err != nil {
		return nil, nil, nil, err
	}
	var report schema3Report
	if err := releasechange.StrictDecode(in.KnowledgeReport, &report); err != nil {
		return nil, nil, nil, fmt.Errorf("decode knowledge report: %w", err)
	}
	if report.Schema != 2 || report.Country != in.Country || report.Rel != in.Rel || report.KnowledgeSHA256 != in.Profile.KnowledgeSHA256 || report.Decisions == nil {
		return nil, nil, nil, fmt.Errorf("knowledge report identity differs")
	}
	var rawRecords []json.RawMessage
	if err := json.Unmarshal(report.Records, &rawRecords); err != nil || rawRecords == nil || len(rawRecords)+len(report.Decisions) > 20000 {
		return nil, nil, nil, fmt.Errorf("invalid knowledge report records")
	}
	records := make([]schema3Record, 0, len(rawRecords))
	for _, raw := range rawRecords {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 6 {
			return nil, nil, nil, fmt.Errorf("invalid knowledge record")
		}
		for _, name := range []string{"id", "kind", "target_key", "outcome", "reason", "observation"} {
			if _, ok := fields[name]; !ok {
				return nil, nil, nil, fmt.Errorf("missing knowledge record field")
			}
		}
		var record schema3Record
		if err := releasechange.StrictDecode(raw, &record); err != nil {
			return nil, nil, nil, fmt.Errorf("decode knowledge record: %w", err)
		}
		if record.Outcome == "stale" {
			if record.Reason == nil || record.Observation == nil {
				return nil, nil, nil, fmt.Errorf("missing stale observation")
			}
			if err := exactSchema3Fields(fields["observation"], "entry", "state"); err != nil {
				return nil, nil, nil, err
			}
		} else if record.Outcome != "applied" && record.Outcome != "redundant" || record.Reason != nil || record.Observation != nil {
			return nil, nil, nil, fmt.Errorf("invalid non-stale record")
		}
		records = append(records, record)
	}
	decisions := make([]ReviewDecision, 0, len(report.Decisions))
	for _, raw := range report.Decisions {
		var values []json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil || len(values) != 5 {
			return nil, nil, nil, fmt.Errorf("invalid projected decision")
		}
		for _, value := range values {
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				return nil, nil, nil, fmt.Errorf("null projected decision field")
			}
		}
		var decision ReviewDecision
		for i, out := range []any{&decision.ID, &decision.Key, &decision.Fingerprint, &decision.Semantics, &decision.FirstRel} {
			if err := json.Unmarshal(values[i], out); err != nil {
				return nil, nil, nil, fmt.Errorf("invalid projected decision field: %w", err)
			}
		}
		decisions = append(decisions, decision)
	}
	return report.Records, records, decisions, nil
}

func parseSchema3Inventory(data []byte) ([]releasechange.StageGap, error) {
	if err := releasechange.PreflightOptInProofJSON(data); err != nil {
		return nil, err
	}
	wrapped := append([]byte(`{"inventory":`), data...)
	wrapped = append(wrapped, '}')
	if _, err := releasechanges.CanonicalPayload(wrapped); err != nil {
		return nil, fmt.Errorf("invalid gap inventory JSON: %w", err)
	}
	var rows [][]string
	if err := json.Unmarshal(data, &rows); err != nil || rows == nil {
		return nil, fmt.Errorf("invalid gap inventory")
	}
	gaps := make([]store.Gap, 0, len(rows))
	stageGaps := make([]releasechange.StageGap, 0, len(rows))
	for _, row := range rows {
		if len(row) != 4 {
			return nil, fmt.Errorf("invalid gap inventory row")
		}
		gaps = append(gaps, store.Gap{Stage: row[0], ItemKey: row[1], Kind: row[2], Detail: row[3]})
		stageGaps = append(stageGaps, releasechange.StageGap{Stage: row[0], ItemKey: row[1], Kind: row[2], Detail: row[3]})
	}
	canonical, err := eval.EncodeGapInventory(gaps)
	if err != nil || !bytes.Equal(canonical, data) {
		return nil, fmt.Errorf("gap inventory is not canonical")
	}
	return stageGaps, nil
}
