package releasechange

import (
	"encoding/json"
	"fmt"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

type Subject struct {
	Type   string   `json:"type"`
	Fields []string `json:"fields"`
}

func (s Subject) Validate() error {
	want := map[string]int{"document": 1, "provision": 2, "relation": 3, "claim": 3, "check_item": 4, "report": 2, "absent_document": 1, detector.SubjectStageItem: 2}[s.Type]
	if want == 0 {
		return fmt.Errorf("unknown subject type %q", s.Type)
	}
	if len(s.Fields) != want {
		return fmt.Errorf("subject %s has %d fields, want %d", s.Type, len(s.Fields), want)
	}
	return nil
}

type FindingsBindings struct {
	Rel                       string `json:"rel"`
	DumpSHA256                string `json:"dump_sha256"`
	BuildArtifactSHA256       string `json:"build_artifact_sha256"`
	ReportSHA256              string `json:"report_sha256"`
	DetectorRegistrySHA256    string `json:"detector_registry_sha256"`
	PredecessorRel            string `json:"predecessor_rel"`
	PredecessorFindingsSHA256 string `json:"predecessor_findings_sha256"`
}

type DetectorCounts struct {
	Complete      bool              `json:"complete"`
	Severity      detector.Severity `json:"severity"`
	Observed      int               `json:"observed"`
	NotObservable int               `json:"not_observable"`
	Excluded      int               `json:"excluded"`
}

type Finding struct {
	Key           string            `json:"key"`
	Detector      string            `json:"detector"`
	Subject       Subject           `json:"subject"`
	Discriminator string            `json:"discriminator"`
	Fingerprint   string            `json:"fingerprint"`
	Semantics     int               `json:"semantics"`
	Severity      detector.Severity `json:"severity"`
	FirstRel      string            `json:"first_rel"`
	Status        string            `json:"status"`
	Carried       bool              `json:"carried"`
}

type ReviewDecision struct {
	ID          string `json:"id"`
	Key         string `json:"key"`
	Fingerprint string `json:"fingerprint"`
	Semantics   int    `json:"semantics"`
	FirstRel    string `json:"first_rel"`
}

type StageGap struct {
	Stage      string  `json:"stage"`
	ItemKey    string  `json:"item_key"`
	Kind       string  `json:"kind"`
	Detail     string  `json:"detail"`
	FindingKey *string `json:"finding_key"`
}

type FindingsFile struct {
	Schema    int                       `json:"schema"`
	Bindings  FindingsBindings          `json:"bindings"`
	Detectors map[string]DetectorCounts `json:"detectors"`
	Findings  []Finding                 `json:"findings"`
	New       []string                  `json:"new"`
	Gone      []string                  `json:"gone"`
	Carried   []string                  `json:"carried"`
	Unmatched []ReviewDecision          `json:"unmatched"`
	GapPolicy *stage.GapPolicy          `json:"gap_policy,omitempty"`
	StageGaps []StageGap                `json:"stage_gaps,omitempty"`
}

func DecodeFindings(data []byte) (FindingsFile, error) {
	var header struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return FindingsFile{}, refuse("decode findings: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return FindingsFile{}, refuse("decode findings fields: %v", err)
	}
	if err := stage.ValidateJSONKeySpellings(fields, "gap_policy", "stage_gaps"); err != nil {
		return FindingsFile{}, refuse("invalid findings field spelling: %v", err)
	}
	_, hasPolicy := fields["gap_policy"]
	_, hasStageGaps := fields["stage_gaps"]
	var file FindingsFile
	switch header.Schema {
	case 2:
		if hasPolicy || hasStageGaps {
			return FindingsFile{}, refuse("schema 2 findings contain schema 3 fields")
		}
		if err := json.Unmarshal(data, &file); err != nil {
			return FindingsFile{}, refuse("decode findings: %v", err)
		}
	case 3:
		if !hasPolicy || !hasStageGaps || string(fields["stage_gaps"]) == "null" {
			return FindingsFile{}, refuse("schema 3 findings require gap policy and stage gaps")
		}
		if err := StrictDecode(data, &file); err != nil {
			return FindingsFile{}, refuse("decode schema 3 findings: %v", err)
		}
		if file.GapPolicy == nil {
			return FindingsFile{}, refuse("schema 3 findings have no gap policy")
		}
		if err := file.GapPolicy.Validate(); err != nil {
			return FindingsFile{}, refuse("invalid findings gap policy: %v", err)
		}
		if err := validateStageGapFields(fields["stage_gaps"]); err != nil {
			return FindingsFile{}, err
		}
		if err := validateStageGaps(file.StageGaps, *file.GapPolicy); err != nil {
			return FindingsFile{}, err
		}
	default:
		return FindingsFile{}, refuse("findings schema %d is unsupported", header.Schema)
	}
	return file, nil
}

func validateStageGapFields(data json.RawMessage) error {
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(data, &rows); err != nil {
		return refuse("decode stage gap fields: %v", err)
	}
	for i, row := range rows {
		if len(row) != 5 {
			return refuse("stage gap row %d has missing fields", i)
		}
		for _, field := range []string{"stage", "item_key", "kind", "detail", "finding_key"} {
			if _, ok := row[field]; !ok {
				return refuse("stage gap row %d is missing %s", i, field)
			}
		}
	}
	return nil
}

func validateStageGaps(rows []StageGap, policy stage.GapPolicy) error {
	migratedKinds := make(map[string]bool, len(policy.Migrations))
	for _, migration := range policy.Migrations {
		migratedKinds[migration.Kind] = true
	}
	previous := ""
	for i, row := range rows {
		if row.Stage == "" || row.Stage == stage.EvidenceStage || row.ItemKey == "" || row.Kind == "" || strings.ContainsRune(row.Stage+row.ItemKey+row.Kind+row.Detail, '\x00') {
			return refuse("stage gap row %d has invalid fields", i)
		}
		if err := detector.ValidateKind(row.Kind); err != nil {
			return refuse("stage gap row %d: %v", i, err)
		}
		if row.FindingKey != nil && *row.FindingKey == "" {
			return refuse("stage gap row %d has an empty finding key", i)
		}
		if migratedKinds[row.Kind] != (row.FindingKey != nil) {
			return refuse("stage gap row %d has a finding key inconsistent with its migration", i)
		}
		key := strings.Join([]string{row.Stage, row.ItemKey, row.Kind, row.Detail}, "\x00")
		if i > 0 && key <= previous {
			return refuse("stage gap rows are not uniquely sorted")
		}
		previous = key
	}
	return nil
}
