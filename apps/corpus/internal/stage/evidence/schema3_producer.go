package evidence

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

type schema3Input struct {
	Country, Rel        string
	SelectedPredecessor string
	Profile             releasechange.GapProfileBinding
	Snapshot            stage.Snapshot
	Bindings            Bindings
	KnowledgeReport     []byte
	Inventory           []byte
	Runs                []detectorRun
	Previous            *releasechange.VerifiedFindingPredecessor
}

type schema3Wire struct {
	Schema    int                       `json:"schema"`
	Bindings  Bindings                  `json:"bindings"`
	Detectors map[string]DetectorCounts `json:"detectors"`
	Findings  []Finding                 `json:"findings"`
	New       []string                  `json:"new"`
	Gone      []string                  `json:"gone"`
	Carried   []string                  `json:"carried"`
	Unmatched []ReviewDecision          `json:"unmatched"`
	GapPolicy *stage.GapPolicy          `json:"gap_policy"`
	StageGaps []releasechange.StageGap  `json:"stage_gaps"`
}

type schema3DecisionIdentity struct {
	key, fingerprint, firstRel string
	semantics                  int
}

func applySchema3Decisions(file *File, decisions []ReviewDecision) error {
	byIdentity := make(map[schema3DecisionIdentity]int, len(decisions))
	for i, decision := range decisions {
		identity := schema3DecisionIdentity{decision.Key, decision.Fingerprint, decision.FirstRel, decision.Semantics}
		if _, exists := byIdentity[identity]; exists {
			return fmt.Errorf("duplicate projected decision occurrence")
		}
		byIdentity[identity] = i
	}
	matched := make([]bool, len(decisions))
	for i := range file.Findings {
		finding := &file.Findings[i]
		identity := schema3DecisionIdentity{finding.Key, finding.Fingerprint, finding.FirstRel, finding.Semantics}
		if index, exists := byIdentity[identity]; exists {
			finding.Status = StatusAccepted
			matched[index] = true
		}
	}
	file.Unmatched = make([]ReviewDecision, 0, len(decisions))
	for i, decision := range decisions {
		if !matched[i] {
			file.Unmatched = append(file.Unmatched, decision)
		}
	}
	return nil
}

func schema3Runs(in schema3Input) ([]detectorRun, map[string]detector.Detector, error) {
	policy := in.Profile.GapPolicy
	if err := policy.Validate(); err != nil || len(policy.Migrations) != 1 {
		return nil, nil, fmt.Errorf("invalid gap policy")
	}
	specs, err := detector.CheckedGapProfile(policy.Migrations[0].Mode, in.Profile.DetectorRegistrySHA256, in.Profile.EvidenceRecipeSHA256)
	if err != nil || !reflect.DeepEqual(specs, in.Profile.Detectors) {
		return nil, nil, fmt.Errorf("invalid compiled gap profile")
	}
	allowed := make(map[string]detector.Detector, len(specs))
	for _, spec := range specs {
		allowed[spec.ID] = spec
	}
	seen := map[string]bool{}
	runs := make([]detectorRun, 0, len(in.Runs))
	for _, run := range in.Runs {
		spec, ok := allowed[run.spec.ID]
		if !ok || run.spec.ID == "knowledge_stale" || seen[run.spec.ID] || !reflect.DeepEqual(run.spec, spec) ||
			run.observation.Observed < 0 || run.observation.NotObservable < 0 || run.observation.Excluded < 0 || run.observation.ObservedCompletely == nil {
			return nil, nil, fmt.Errorf("incomplete or invalid cross-signal detector")
		}
		seen[run.spec.ID] = true
		runs = append(runs, run)
	}
	if len(seen) != len(specs)-1 {
		return nil, nil, fmt.Errorf("missing cross-signal detector")
	}
	return runs, allowed, nil
}

func produceSchema3(in schema3Input) ([]byte, error) {
	if in.Previous == nil || in.Previous.Findings == nil {
		return nil, fmt.Errorf("verified predecessor is unavailable")
	}
	if in.SelectedPredecessor == "" || in.SelectedPredecessor != in.Previous.Release {
		return nil, fmt.Errorf("selected report predecessor differs from verified predecessor")
	}
	runs, specs, err := schema3Runs(in)
	if err != nil {
		return nil, err
	}
	recordsRaw, records, decisions, err := parseSchema3Report(in)
	if err != nil {
		return nil, err
	}
	stageGaps, err := parseSchema3Inventory(in.Inventory)
	if err != nil {
		return nil, err
	}
	previousCross := File{Findings: []Finding{}}
	previousByKey := make(map[string]Finding, len(in.Previous.Findings))
	observed := map[string]bool{}
	for _, previous := range in.Previous.Findings {
		if _, exists := previousByKey[previous.Key]; exists {
			return nil, fmt.Errorf("duplicate predecessor finding")
		}
		previousByKey[previous.Key] = previous
		if previous.Detector == "knowledge_stale" {
			if previous.Subject.Type != "stage_item" || len(previous.Subject.Fields) != 2 || previous.Subject.Fields[0] != "build" {
				return nil, fmt.Errorf("invalid migrated predecessor subject")
			}
			observed[previous.Subject.Fields[1]] = true
		} else {
			previousCross.Findings = append(previousCross.Findings, previous)
		}
	}
	bindings := in.Bindings
	bindings.Rel = in.Rel
	bindings.DetectorRegistrySHA256 = hashPrefix + in.Profile.DetectorRegistrySHA256
	bindings.EvidenceRecipeSHA256 = hashPrefix + in.Profile.EvidenceRecipeSHA256
	bindings.StageGapsSHA256 = hashPrefix + bareSHA256(in.Inventory)
	bindings.PredecessorRel = in.Previous.Release
	bindings.PredecessorFindingsSHA256 = prefixedOrNone(in.Previous.FindingsSHA256)
	file, err := compute(computeInput{Rel: in.Rel, Bindings: bindings, Runs: runs, Previous: &previousCross})
	if err != nil {
		return nil, err
	}
	file.Schema = 3
	policy := in.Profile.GapPolicy
	file.GapPolicy = &policy
	file.StageGaps = stageGaps
	gapByRow := make(map[[4]string]int, len(stageGaps))
	for i, gap := range stageGaps {
		gapByRow[[4]string{gap.Stage, gap.ItemKey, gap.Kind, gap.Detail}] = i
	}
	migrated := map[string]bool{}
	for _, record := range records {
		observed[record.TargetKey] = true
		if record.Outcome != "stale" {
			continue
		}
		row := []string{"build", record.TargetKey, "knowledge_stale", record.ID + ":" + *record.Reason}
		key, fingerprint, hashErr := releasechange.KnowledgeStaleHashes(record.Observation.Entry, record.Observation.State, row)
		if hashErr != nil {
			return nil, hashErr
		}
		index, found := gapByRow[[4]string{row[0], row[1], row[2], row[3]}]
		if !found || migrated[key] {
			return nil, fmt.Errorf("stale observation has no unique gap")
		}
		migrated[key] = true
		file.StageGaps[index].FindingKey = &key
		finding := Finding{Key: key, Detector: "knowledge_stale", Subject: Subject{Type: "stage_item", Fields: []string{"build", record.TargetKey}}, Discriminator: row[3], Fingerprint: fingerprint, Semantics: 2, Severity: specs["knowledge_stale"].Severity, FirstRel: in.Rel, Status: StatusOpen}
		if previous, exists := previousByKey[key]; exists && previous.Fingerprint == fingerprint && previous.Semantics == finding.Semantics {
			finding.FirstRel = previous.FirstRel
		}
		if finding.FirstRel == in.Rel {
			file.New = append(file.New, key)
		}
		file.Findings = append(file.Findings, finding)
	}
	for key, previous := range previousByKey {
		if previous.Detector == "knowledge_stale" && !migrated[key] {
			file.Gone = append(file.Gone, key)
		}
	}
	for i := range file.Findings {
		if file.Findings[i].Carried {
			spec, ok := specs[file.Findings[i].Detector]
			if !ok {
				return nil, fmt.Errorf("carried finding has no detector")
			}
			file.Findings[i].Severity = spec.Severity
		}
	}
	file.Detectors["knowledge_stale"] = DetectorCounts{Complete: true, Severity: specs["knowledge_stale"].Severity, Observed: len(observed)}
	if err = applySchema3Decisions(&file, decisions); err != nil {
		return nil, err
	}
	slices.SortFunc(file.Findings, func(a, b Finding) int { return strings.Compare(a.Key, b.Key) })
	slices.Sort(file.New)
	slices.Sort(file.Gone)
	slices.Sort(file.Carried)
	return encodeSchema3(file, recordsRaw, decisions, in)
}

func encodeSchema3(file File, records json.RawMessage, decisions []ReviewDecision, in schema3Input) ([]byte, error) {
	wire := schema3Wire(file)
	data, err := json.MarshalIndent(wire, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode schema 3 findings: %w", err)
	}
	data = append(data, '\n')
	if len(data) > 16*1024*1024 {
		return nil, fmt.Errorf("findings exceed proof size limit")
	}
	decoded, err := releasechange.DecodeFindingReview(data)
	if err != nil {
		return nil, fmt.Errorf("decode emitted findings: %w", err)
	}
	if err = releasechange.VerifyGapProfileBinding(in.Profile, in.Snapshot, decoded, in.Snapshot.GapPolicy); err != nil {
		return nil, err
	}
	if err = releasechange.VerifyKnowledgeStaleCoverage(records, decoded, *in.Previous); err != nil {
		return nil, err
	}
	if err = releasechange.VerifyFindingReview(decoded, *in.Previous, decisions); err != nil {
		return nil, err
	}
	return data, nil
}
