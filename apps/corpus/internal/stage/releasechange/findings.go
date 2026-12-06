package releasechange

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/internal/releasechanges"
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
	StageGapsSHA256           string `json:"stage_gaps_sha256,omitempty"`
	EvidenceRecipeSHA256      string `json:"evidence_recipe_sha256,omitempty"`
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
		var bindings map[string]json.RawMessage
		if raw, ok := fields["bindings"]; ok {
			if err := json.Unmarshal(raw, &bindings); err != nil {
				return FindingsFile{}, refuse("invalid findings bindings: %v", err)
			}
		}
		if err := stage.ValidateJSONKeySpellings(bindings, "stage_gaps_sha256", "evidence_recipe_sha256"); err != nil {
			return FindingsFile{}, refuse("invalid findings binding spelling: %v", err)
		}
		if _, ok := bindings["stage_gaps_sha256"]; ok {
			return FindingsFile{}, refuse("schema 2 findings contain schema 3 binding")
		}
		if _, ok := bindings["evidence_recipe_sha256"]; ok {
			return FindingsFile{}, refuse("schema 2 findings contain schema 3 binding")
		}
		if hasPolicy || hasStageGaps {
			return FindingsFile{}, refuse("schema 2 findings contain schema 3 fields")
		}
		if err := json.Unmarshal(data, &file); err != nil {
			return FindingsFile{}, refuse("decode findings: %v", err)
		}
	case 3:
		if err := PreflightOptInProofJSON(data); err != nil {
			return FindingsFile{}, refuse("invalid schema 3 JSON: %v", err)
		}
		if _, err := releasechanges.CanonicalPayload(data); err != nil {
			return FindingsFile{}, refuse("invalid schema 3 JSON: %v", err)
		}
		if err := validateSchema3Fields(fields); err != nil {
			return FindingsFile{}, err
		}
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
		if len(file.GapPolicy.Migrations) != 1 || !validFindingHash(file.Bindings.StageGapsSHA256) || !validFindingHash(file.Bindings.EvidenceRecipeSHA256) ||
			!validFindingHash(file.Bindings.DumpSHA256) || !validFindingHash(file.Bindings.BuildArtifactSHA256) ||
			!validFindingHash(file.Bindings.ReportSHA256) || !validFindingHash(file.Bindings.DetectorRegistrySHA256) ||
			(file.Bindings.PredecessorFindingsSHA256 != "none" && !validFindingHash(file.Bindings.PredecessorFindingsSHA256)) {
			return FindingsFile{}, refuse("invalid schema 3 policy or bindings")
		}
		if err := validateStageGapFields(fields["stage_gaps"]); err != nil {
			return FindingsFile{}, err
		}
		if err := validateStageGaps(file.StageGaps, *file.GapPolicy); err != nil {
			return FindingsFile{}, err
		}
		if err := validateSchema3Evidence(file); err != nil {
			return FindingsFile{}, err
		}
	default:
		return FindingsFile{}, refuse("findings schema %d is unsupported", header.Schema)
	}
	return file, nil
}

func validateStageGaps(rows []StageGap, policy stage.GapPolicy) error {
	migratedKinds := make(map[string]bool, len(policy.Migrations))
	for _, migration := range policy.Migrations {
		migratedKinds[migration.Kind] = true
	}
	previous := ""
	for i, row := range rows {
		if !validGapStage(row.Stage) || row.ItemKey == "" || row.Kind == "" || strings.ContainsRune(row.Stage+row.ItemKey+row.Kind+row.Detail, '\x00') {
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

func validateSchema3Evidence(file FindingsFile) error {
	inventory := make([][]string, 0, len(file.StageGaps))
	for _, row := range file.StageGaps {
		inventory = append(inventory, []string{row.Stage, row.ItemKey, row.Kind, row.Detail})
	}
	digest, err := hashIdentity(inventory)
	if err != nil || digest != file.Bindings.StageGapsSHA256 {
		return refuse("stage gaps digest differs from inventory")
	}
	modes := make(map[string]string, len(file.GapPolicy.Migrations))
	for _, migration := range file.GapPolicy.Migrations {
		modes[migration.Kind] = migration.Mode
	}
	for name, counts := range file.Detectors {
		if !counts.Complete || !validSeverity(counts.Severity) || counts.Observed < 0 || counts.NotObservable < 0 || counts.Excluded < 0 {
			return refuse("invalid detector counts or severity: %s", name)
		}
	}
	for kind, mode := range modes {
		counts, ok := file.Detectors[kind]
		if !ok {
			return refuse("migration detector is missing: %s", kind)
		}
		if counts.Severity != migrationSeverity(mode) {
			return refuse("migration detector severity differs from its mode: %s", kind)
		}
	}
	findings := make(map[string]Finding, len(file.Findings))
	for _, finding := range file.Findings {
		if finding.Key == "" || finding.Detector == "" || finding.Status != "open" && finding.Status != "accepted" ||
			!validSeverity(finding.Severity) || finding.Semantics < 1 {
			return refuse("invalid schema 3 finding")
		}
		if finding.Status == "open" {
			entry, ok := file.Detectors[finding.Detector]
			if !ok || entry.Severity == detector.Blocking {
				return refuse("open finding of a blocking or unlisted detector: %s", finding.Key)
			}
		}
		if _, exists := findings[finding.Key]; exists {
			return refuse("duplicate schema 3 finding key: %s", finding.Key)
		}
		findings[finding.Key] = finding
	}
	referenced := make(map[string]bool, len(file.StageGaps))
	for _, row := range file.StageGaps {
		if row.FindingKey == nil {
			continue
		}
		finding, ok := findings[*row.FindingKey]
		if !ok {
			return refuse("stage gap finding is missing: %s", *row.FindingKey)
		}
		mode := modes[row.Kind]
		key, err := hashIdentity([]any{row.Kind, detector.SubjectStageItem, []string{row.Stage, row.ItemKey}, row.Detail})
		if err != nil {
			return refuse("hash stage gap finding identity: %v", err)
		}
		if finding.Key != key || finding.Detector != row.Kind || finding.Subject.Type != detector.SubjectStageItem ||
			len(finding.Subject.Fields) != 2 || finding.Subject.Fields[0] != row.Stage || finding.Subject.Fields[1] != row.ItemKey ||
			finding.Discriminator != row.Detail || !validFindingHash(finding.Fingerprint) ||
			finding.Semantics != 2 || finding.Severity != migrationSeverity(mode) || finding.Carried {
			return refuse("stage gap finding identity differs: %s", row.Kind)
		}
		referenced[finding.Key] = true
	}
	for _, finding := range file.Findings {
		mode, migrated := modes[finding.Detector]
		if !migrated {
			continue
		}
		if finding.Severity != migrationSeverity(mode) || finding.Subject.Type != detector.SubjectStageItem ||
			len(finding.Subject.Fields) != 2 || finding.Discriminator == "" || finding.Carried ||
			finding.Semantics != 2 || !validFindingHash(finding.Fingerprint) {
			return refuse("migrated finding identity is invalid: %s", finding.Key)
		}
		key, err := hashIdentity([]any{finding.Detector, finding.Subject.Type, finding.Subject.Fields, finding.Discriminator})
		if err != nil {
			return refuse("hash migrated finding identity: %v", err)
		}
		if finding.Key != key {
			return refuse("migrated finding key is invalid: %s", finding.Key)
		}
		if referenced[finding.Key] == finding.Carried {
			return refuse("migrated finding carry state disagrees with inventory: %s", finding.Key)
		}
	}
	return nil
}

func validSeverity(value detector.Severity) bool {
	return value == detector.Blocking || value == detector.Review || value == detector.Info
}

func validFindingHash(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value[7:])
	return err == nil
}

func migrationSeverity(mode string) detector.Severity {
	if mode == "enforce" {
		return detector.Blocking
	}
	return detector.Review
}

func hashIdentity(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}
