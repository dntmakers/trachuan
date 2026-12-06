package releasechange

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/releasechanges"
)

type HistoricalFindingBindings struct {
	Release             string
	PreviousRelease     string
	CurrentRelease      string
	DumpSHA256          string
	BuildArtifactSHA256 string
	ReportSHA256        string
}

func validateHistoricalRawFields(data []byte) error {
	if err := PreflightOptInProofJSON(data); err != nil {
		return err
	}
	if _, err := releasechanges.CanonicalPayload(data); err != nil {
		return fmt.Errorf("invalid predecessor JSON: %w", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return fmt.Errorf("decode predecessor fields: %w", err)
	}
	if err := requiredFields(root, []string{"schema", "bindings", "detectors", "findings", "new", "gone", "carried", "unmatched"}); err != nil {
		return err
	}
	var bindings map[string]json.RawMessage
	if err := json.Unmarshal(root["bindings"], &bindings); err != nil {
		return fmt.Errorf("invalid predecessor bindings: %w", err)
	}
	if err := requiredFields(bindings, []string{"rel", "dump_sha256", "build_artifact_sha256", "report_sha256", "detector_registry_sha256", "predecessor_rel", "predecessor_findings_sha256"}); err != nil {
		return err
	}
	var detectors map[string]map[string]json.RawMessage
	if err := json.Unmarshal(root["detectors"], &detectors); err != nil || detectors == nil {
		return fmt.Errorf("invalid predecessor detector map")
	}
	for _, count := range detectors {
		if err := requiredFields(count, []string{"complete", "severity", "observed", "not_observable", "excluded"}); err != nil {
			return err
		}
	}
	var findings []map[string]json.RawMessage
	if err := json.Unmarshal(root["findings"], &findings); err != nil || findings == nil {
		return fmt.Errorf("invalid predecessor findings")
	}
	for _, finding := range findings {
		if err := requiredFields(finding, []string{"key", "detector", "subject", "discriminator", "fingerprint", "semantics", "severity", "first_rel", "status", "carried"}); err != nil {
			return err
		}
		var subject map[string]json.RawMessage
		if err := json.Unmarshal(finding["subject"], &subject); err != nil {
			return fmt.Errorf("invalid predecessor subject: %w", err)
		}
		if err := requiredFields(subject, []string{"type", "fields"}); err != nil {
			return err
		}
	}
	var unmatched []map[string]json.RawMessage
	if err := json.Unmarshal(root["unmatched"], &unmatched); err != nil || unmatched == nil {
		return fmt.Errorf("invalid predecessor unmatched decisions")
	}
	for _, decision := range unmatched {
		if err := requiredFields(decision, []string{"id", "key", "fingerprint", "semantics", "first_rel"}); err != nil {
			return err
		}
	}
	return nil
}

func ValidateHistoricalPredecessorWire(data []byte, binding HistoricalFindingBindings) (FindingsFile, error) {
	if strconv.IntSize != 64 {
		return FindingsFile{}, fmt.Errorf("historical predecessor requires 64-bit reader")
	}
	if err := validateHistoricalRawFields(data); err != nil {
		return FindingsFile{}, err
	}
	var file FindingsFile
	if err := StrictDecode(data, &file); err != nil {
		return FindingsFile{}, fmt.Errorf("decode historical predecessor: %w", err)
	}
	if file.Schema != 2 {
		return FindingsFile{}, fmt.Errorf("historical predecessor requires schema 2")
	}
	if order, err := compareFindingReleases(binding.Release, binding.CurrentRelease); err != nil || order >= 0 {
		return FindingsFile{}, fmt.Errorf("predecessor must precede current release")
	}
	if binding.PreviousRelease != "none" {
		if order, err := compareFindingReleases(binding.PreviousRelease, binding.Release); err != nil || order >= 0 {
			return FindingsFile{}, fmt.Errorf("invalid predecessor ancestry")
		}
	}
	for _, digest := range []string{binding.DumpSHA256, binding.BuildArtifactSHA256, binding.ReportSHA256} {
		if !validFindingHash("sha256:" + digest) {
			return FindingsFile{}, fmt.Errorf("invalid signed predecessor binding")
		}
	}
	b := file.Bindings
	if b.Rel != binding.Release || b.PredecessorRel != binding.PreviousRelease || b.DumpSHA256 != "sha256:"+binding.DumpSHA256 ||
		b.BuildArtifactSHA256 != "sha256:"+binding.BuildArtifactSHA256 || b.ReportSHA256 != "sha256:"+binding.ReportSHA256 ||
		(b.PredecessorFindingsSHA256 != "none" && !validFindingHash(b.PredecessorFindingsSHA256)) || !validFindingHash(b.DetectorRegistrySHA256) {
		return FindingsFile{}, fmt.Errorf("predecessor bindings differ from signed manifest")
	}
	previous := VerifiedFindingPredecessor{Schema: 2, Release: binding.Release, RegistrySHA256: strings.TrimPrefix(b.DetectorRegistrySHA256, "sha256:"), Findings: []Finding{}}
	specs, err := previousSpecs(previous)
	if err != nil {
		return FindingsFile{}, err
	}
	if len(file.Detectors) != len(specs) {
		return FindingsFile{}, fmt.Errorf("invalid predecessor detector set")
	}
	for id, spec := range specs {
		count, ok := file.Detectors[id]
		if !ok || !count.Complete || count.Severity != spec.Severity || count.Observed < 0 || count.NotObservable < 0 || count.Excluded < 0 {
			return FindingsFile{}, fmt.Errorf("invalid predecessor detector count")
		}
	}
	newKeys, err := coverageFindingKeys(file.New)
	if err != nil {
		return FindingsFile{}, err
	}
	goneKeys, err := coverageFindingKeys(file.Gone)
	if err != nil {
		return FindingsFile{}, err
	}
	carriedKeys, err := coverageFindingKeys(file.Carried)
	if err != nil {
		return FindingsFile{}, err
	}
	found, expectedNew, expectedCarried := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, finding := range file.Findings {
		spec, ok := specs[finding.Detector]
		if !ok {
			return FindingsFile{}, fmt.Errorf("unknown predecessor detector")
		}
		if err = validateReviewFinding(finding, spec, binding.Release, 2); err != nil {
			return FindingsFile{}, err
		}
		if finding.Carried || finding.FirstRel != binding.Release {
			if binding.PreviousRelease == "none" {
				return FindingsFile{}, fmt.Errorf("invalid inherited predecessor occurrence")
			}
			if order, orderErr := compareFindingReleases(finding.FirstRel, binding.PreviousRelease); orderErr != nil || order > 0 {
				return FindingsFile{}, fmt.Errorf("invalid inherited predecessor occurrence")
			}
		}
		if found[finding.Key] {
			return FindingsFile{}, fmt.Errorf("duplicate predecessor finding")
		}
		found[finding.Key] = true
		if finding.Carried {
			expectedCarried[finding.Key] = true
		} else if finding.FirstRel == binding.Release {
			expectedNew[finding.Key] = true
		}
	}
	if !equalCoverageKeys(newKeys, expectedNew) || !equalCoverageKeys(carriedKeys, expectedCarried) {
		return FindingsFile{}, fmt.Errorf("invalid predecessor finding accounting")
	}
	for key := range goneKeys {
		if found[key] || carriedKeys[key] {
			return FindingsFile{}, fmt.Errorf("invalid predecessor gone key")
		}
	}
	lastID := ""
	occurrences := map[decisionOccurrence]bool{}
	for _, decision := range file.Unmatched {
		if err = validateFrozenDecision(decision); err != nil {
			return FindingsFile{}, err
		}
		occurrence := decisionIdentity(decision)
		if decision.ID <= lastID || occurrences[occurrence] {
			return FindingsFile{}, fmt.Errorf("invalid predecessor unmatched decision order or occurrence")
		}
		lastID = decision.ID
		occurrences[occurrence] = true
	}
	return file, nil
}
