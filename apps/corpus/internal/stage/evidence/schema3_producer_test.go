package evidence

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func syntheticSchema3Input(t *testing.T, mode string) (schema3Input, json.RawMessage, []ReviewDecision) {
	t.Helper()
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/knowledge-coverage-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string
		Records  json.RawMessage
		Findings releasechange.FindingsFile
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	first := cases[0]
	registry, recipe, err := detector.GapProfilePins(mode)
	if err != nil {
		t.Fatal(err)
	}
	specs, err := detector.CheckedGapProfile(mode, registry, recipe)
	if err != nil {
		t.Fatal(err)
	}
	policy := stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: mode}}}
	profile := releasechange.GapProfileBinding{Version: 1, ObservationContract: "knowledge-stale-observation/1", GapPolicy: policy,
		DetectorRegistrySHA256: registry, EvidenceRecipeSHA256: recipe, Detectors: specs, KnowledgeSHA256: strings.Repeat("a", 64), KnowledgeReportSHA256: strings.Repeat("b", 64)}
	runs := []detectorRun{}
	for _, spec := range specs {
		if spec.ID == "knowledge_stale" {
			continue
		}
		runs = append(runs, detectorRun{spec: spec, observation: Observation{ObservedCompletely: func(Subject) bool { return false }}})
	}
	rows := make([][]string, 0, len(first.Findings.StageGaps))
	for _, row := range first.Findings.StageGaps {
		rows = append(rows, []string{row.Stage, row.ItemKey, row.Kind, row.Detail})
	}
	inventory, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	decisions := []ReviewDecision{}
	projected := [][]any{}
	if mode == "enforce" {
		f := first.Findings.Findings[0]
		decisions = append(decisions, ReviewDecision{ID: "decision-1", Key: f.Key, Fingerprint: f.Fingerprint, Semantics: 2, FirstRel: "20990101_1"})
		projected = append(projected, []any{"decision-1", f.Key, f.Fingerprint, 2, "20990101_1"})
	}
	report, err := json.Marshal(map[string]any{"schema": 2, "country": "vn", "rel": "20990101_1", "knowledge_sha256": profile.KnowledgeSHA256, "records": first.Records, "decisions": projected})
	if err != nil {
		t.Fatal(err)
	}
	profile.KnowledgeReportSHA256 = bareSHA256(report)
	previous := &releasechange.VerifiedFindingPredecessor{Schema: 0, Release: "20981231_1", FindingsSHA256: "none", Findings: []releasechange.Finding{}}
	in := schema3Input{Country: "vn", Rel: "20990101_1", SelectedPredecessor: "20981231_1", Profile: profile, Snapshot: stage.Snapshot{GapPolicy: &policy, ExtractRecordContract: stage.ExtractRecordV1, Recipes: map[string]string{"evidence": recipe}},
		Bindings:        Bindings{DumpSHA256: hashPrefix + strings.Repeat("c", 64), BuildArtifactSHA256: hashPrefix + strings.Repeat("d", 64), ReportSHA256: hashPrefix + strings.Repeat("e", 64)},
		KnowledgeReport: report, Inventory: inventory, Runs: runs, Previous: previous}
	return in, first.Records, decisions
}

func TestSchema3RecipeUsesReviewedPins(t *testing.T) {
	for _, mode := range []string{"observe", "enforce"} {
		_, expected, err := detector.GapProfilePins(mode)
		if err != nil {
			t.Fatal(err)
		}
		policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: mode}}}
		if got := New(Config{}).Recipe(stage.Snapshot{GapPolicy: policy}); got != expected {
			t.Fatalf("mode %s recipe %s, want %s", mode, got, expected)
		}
	}
}

func TestSchema3ProducerBytesPassConsumers(t *testing.T) {
	for _, mode := range []string{"observe", "enforce"} {
		t.Run(mode, func(t *testing.T) {
			in, records, decisions := syntheticSchema3Input(t, mode)
			data, err := produceSchema3(in)
			if err != nil {
				t.Fatal(err)
			}
			file, err := releasechange.DecodeFindingReview(data)
			if err != nil {
				t.Fatalf("decode emitted bytes: %v", err)
			}
			if err = releasechange.VerifyKnowledgeStaleCoverage(records, file, *in.Previous); err != nil {
				t.Fatalf("K: %v", err)
			}
			if err = releasechange.VerifyFindingReview(file, *in.Previous, decisions); err != nil {
				t.Fatalf("V: %v", err)
			}
			if file.Schema != 3 || len(file.StageGaps) != 1 || len(file.Findings) != 1 {
				t.Fatalf("wrong schema or counts: %+v", file)
			}
		})
	}
}

func setSchema3Decisions(t *testing.T, in *schema3Input, decisions []ReviewDecision) {
	t.Helper()
	var report map[string]json.RawMessage
	if err := json.Unmarshal(in.KnowledgeReport, &report); err != nil {
		t.Fatal(err)
	}
	projected := make([][]any, 0, len(decisions))
	for _, d := range decisions {
		projected = append(projected, []any{d.ID, d.Key, d.Fingerprint, d.Semantics, d.FirstRel})
	}
	data, err := json.Marshal(projected)
	if err != nil {
		t.Fatal(err)
	}
	report["decisions"] = data
	in.KnowledgeReport, err = json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	in.Profile.KnowledgeReportSHA256 = bareSHA256(in.KnowledgeReport)
}

func TestSchema3ProducerCrossSignalGoneAndCarried(t *testing.T) {
	in, records, _ := syntheticSchema3Input(t, "observe")
	byID := map[string]detector.Detector{}
	for i := range in.Runs {
		byID[in.Runs[i].spec.ID] = in.Runs[i].spec
		if in.Runs[i].spec.ID == detector.ExternalReport {
			in.Runs[i].observation.ObservedCompletely = func(Subject) bool { return true }
		}
	}
	gone, err := firedFinding(byID[detector.ExternalReport], Fired{Subject: Subject{Type: "report", Fields: []string{"eval", "case-1"}}, Discriminator: "none", FingerprintInputs: []string{"old"}}, "20981230")
	if err != nil {
		t.Fatal(err)
	}
	carried, err := firedFinding(byID[detector.UnmatchedOperativeClaim], Fired{Subject: Subject{Type: "claim", Fields: []string{"vn:vbpl:9", "dieu-1", "0"}}, Severity: detector.Info, FingerprintInputs: []string{"old"}}, "20981230")
	if err != nil {
		t.Fatal(err)
	}
	carried.Carried, carried.Status = true, StatusAccepted
	in.Previous = &releasechange.VerifiedFindingPredecessor{Schema: 2, Release: "20981231_1", RegistrySHA256: "26b1fc88be8a44fd4c63d51ce161794681e3fa8534530c95def3c56e5569e3f9", FindingsSHA256: strings.Repeat("f", 64), Findings: []Finding{gone, carried}}
	decision := ReviewDecision{ID: "decision-1", Key: carried.Key, Fingerprint: carried.Fingerprint, Semantics: carried.Semantics, FirstRel: carried.FirstRel}
	setSchema3Decisions(t, &in, []ReviewDecision{decision})
	data, err := produceSchema3(in)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(in.Runs)
	slices.Reverse(in.Previous.Findings)
	reordered, err := produceSchema3(in)
	if err != nil || !bytes.Equal(data, reordered) {
		t.Fatalf("output changed with detector or predecessor order: %v", err)
	}
	file, err := releasechange.DecodeFindingReview(data)
	if err != nil {
		t.Fatal(err)
	}
	if err = releasechange.VerifyKnowledgeStaleCoverage(records, file, *in.Previous); err != nil {
		t.Fatal(err)
	}
	if err = releasechange.VerifyFindingReview(file, *in.Previous, []ReviewDecision{decision}); err != nil {
		t.Fatal(err)
	}
	if len(file.Gone) != 1 || file.Gone[0] != gone.Key || len(file.Carried) != 1 || file.Carried[0] != carried.Key {
		t.Fatalf("wrong predecessor accounting: gone=%v carried=%v", file.Gone, file.Carried)
	}
	for _, finding := range file.Findings {
		if finding.Key == carried.Key && (finding.Severity != detector.Review || finding.Status != StatusAccepted || finding.FirstRel != carried.FirstRel) {
			t.Fatalf("carried finding not refreshed: %+v", finding)
		}
	}
}

func TestSchema3ProducerObserveToEnforceKeepsOccurrence(t *testing.T) {
	in, records, decisions := syntheticSchema3Input(t, "enforce")
	priorRegistry, priorRecipe, err := detector.GapProfilePins("observe")
	if err != nil {
		t.Fatal(err)
	}
	decision := decisions[0]
	decision.FirstRel = "20981230"
	prior := Finding{Key: decision.Key, Detector: "knowledge_stale", Subject: Subject{Type: "stage_item", Fields: []string{"build", "vn:vbpl:1"}}, Discriminator: "claim-1:document_absent", Fingerprint: decision.Fingerprint, Semantics: 2, Severity: detector.Review, FirstRel: decision.FirstRel, Status: StatusAccepted}
	in.Previous = &releasechange.VerifiedFindingPredecessor{Schema: 3, Release: "20981231_1", RegistrySHA256: priorRegistry, Mode: "observe", EvidenceRecipeSHA256: priorRecipe, FindingsSHA256: strings.Repeat("f", 64), Findings: []Finding{prior}}
	setSchema3Decisions(t, &in, []ReviewDecision{decision})
	data, err := produceSchema3(in)
	if err != nil {
		t.Fatal(err)
	}
	file, err := releasechange.DecodeFindingReview(data)
	if err != nil {
		t.Fatal(err)
	}
	if err = releasechange.VerifyKnowledgeStaleCoverage(records, file, *in.Previous); err != nil {
		t.Fatal(err)
	}
	if err = releasechange.VerifyFindingReview(file, *in.Previous, []ReviewDecision{decision}); err != nil {
		t.Fatal(err)
	}
	if len(file.New) != 0 || len(file.Findings) != 1 || file.Findings[0].FirstRel != prior.FirstRel || file.Findings[0].Severity != detector.Blocking || file.Findings[0].Status != StatusAccepted {
		t.Fatalf("wrong migrated occurrence: %+v", file)
	}
}

func TestSchema3ProducerPriorMigratedFindingIsGone(t *testing.T) {
	in, records, decisions := syntheticSchema3Input(t, "observe")
	priorSubject := Subject{Type: "stage_item", Fields: []string{"build", "vn:vbpl:9"}}
	key, err := hashValue([]any{"knowledge_stale", priorSubject.Type, priorSubject.Fields, "old-claim:baseline"})
	if err != nil {
		t.Fatal(err)
	}
	prior := Finding{Key: key, Detector: "knowledge_stale", Subject: priorSubject, Discriminator: "old-claim:baseline", Fingerprint: hashPrefix + strings.Repeat("a", 64), Semantics: 2, Severity: detector.Review, FirstRel: "20981230", Status: StatusAccepted}
	in.Previous = &releasechange.VerifiedFindingPredecessor{Schema: 3, Release: "20981231_1", RegistrySHA256: in.Profile.DetectorRegistrySHA256, Mode: "observe", EvidenceRecipeSHA256: in.Profile.EvidenceRecipeSHA256, FindingsSHA256: strings.Repeat("f", 64), Findings: []Finding{prior}}
	data, err := produceSchema3(in)
	if err != nil {
		t.Fatal(err)
	}
	file, err := releasechange.DecodeFindingReview(data)
	if err != nil {
		t.Fatal(err)
	}
	if err = releasechange.VerifyKnowledgeStaleCoverage(records, file, *in.Previous); err != nil {
		t.Fatal(err)
	}
	if err = releasechange.VerifyFindingReview(file, *in.Previous, decisions); err != nil {
		t.Fatal(err)
	}
	if len(file.Gone) != 1 || file.Gone[0] != key || file.Detectors["knowledge_stale"].Observed != 2 {
		t.Fatalf("wrong migrated disappearance: %+v", file)
	}
}

func TestSchema3ProducerTwoStaleClaimsOnOneTarget(t *testing.T) {
	in, _, _ := syntheticSchema3Input(t, "observe")
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/knowledge-coverage-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string
		Records  json.RawMessage
		Findings releasechange.FindingsFile
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	var selected *struct {
		Name     string
		Records  json.RawMessage
		Findings releasechange.FindingsFile
	}
	for i := range cases {
		if cases[i].Name == "two stale claims on one target" {
			selected = &cases[i]
			break
		}
	}
	if selected == nil {
		t.Fatal("missing synthetic case")
	}
	var report map[string]json.RawMessage
	if err = json.Unmarshal(in.KnowledgeReport, &report); err != nil {
		t.Fatal(err)
	}
	report["records"] = selected.Records
	in.KnowledgeReport, err = json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	in.Profile.KnowledgeReportSHA256 = bareSHA256(in.KnowledgeReport)
	rows := make([][]string, 0, len(selected.Findings.StageGaps))
	for _, row := range selected.Findings.StageGaps {
		rows = append(rows, []string{row.Stage, row.ItemKey, row.Kind, row.Detail})
	}
	in.Inventory, err = json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	output, err := produceSchema3(in)
	if err != nil {
		t.Fatal(err)
	}
	file, err := releasechange.DecodeFindingReview(output)
	if err != nil {
		t.Fatal(err)
	}
	if err = releasechange.VerifyKnowledgeStaleCoverage(selected.Records, file, *in.Previous); err != nil {
		t.Fatal(err)
	}
	if err = releasechange.VerifyFindingReview(file, *in.Previous, []ReviewDecision{}); err != nil {
		t.Fatal(err)
	}
	if len(file.Findings) != 2 || file.Findings[0].Key == file.Findings[1].Key || file.Detectors["knowledge_stale"].Observed != 1 {
		t.Fatalf("wrong multi-claim output: %+v", file)
	}
}

func TestSchema3ProducerEmptyKnowledgeKeepsRequiredArrays(t *testing.T) {
	in, _, _ := syntheticSchema3Input(t, "observe")
	in.Profile.KnowledgeSHA256 = "none"
	in.Profile.KnowledgeReportSHA256 = "none"
	in.KnowledgeReport = nil
	in.Inventory = []byte("[]")
	data, err := produceSchema3(in)
	if err != nil {
		t.Fatal(err)
	}
	file, err := releasechange.DecodeFindingReview(data)
	if err != nil {
		t.Fatal(err)
	}
	if file.StageGaps == nil || len(file.StageGaps) != 0 || file.Findings == nil || len(file.Findings) != 0 {
		t.Fatalf("missing empty schema 3 arrays: %s", data)
	}
	if err = releasechange.VerifyKnowledgeStaleCoverage([]byte("[]"), file, *in.Previous); err != nil {
		t.Fatal(err)
	}
	if err = releasechange.VerifyFindingReview(file, *in.Previous, []ReviewDecision{}); err != nil {
		t.Fatal(err)
	}
}

func mutateSchema3Report(t *testing.T, in *schema3Input, change func(map[string]any)) {
	t.Helper()
	var report map[string]any
	if err := json.Unmarshal(in.KnowledgeReport, &report); err != nil {
		t.Fatal(err)
	}
	change(report)
	var err error
	in.KnowledgeReport, err = json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	in.Profile.KnowledgeReportSHA256 = bareSHA256(in.KnowledgeReport)
}

func TestSchema3ProducerRejectsIncompleteInputs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*schema3Input)
	}{
		{"missing gap", func(in *schema3Input) { in.Inventory = []byte("[]") }},
		{"noncanonical gap inventory", func(in *schema3Input) { in.Inventory = append(in.Inventory, ' ') }},
		{"wrong stale reason", func(in *schema3Input) {
			mutateSchema3Report(t, in, func(report map[string]any) { report["records"].([]any)[0].(map[string]any)["reason"] = "baseline" })
		}},
		{"record identity differs from claim", func(in *schema3Input) {
			mutateSchema3Report(t, in, func(report map[string]any) { report["records"].([]any)[0].(map[string]any)["kind"] = "relation" })
		}},
		{"extra migrated gap", func(in *schema3Input) {
			in.Inventory = []byte(`[["build","vn:vbpl:1","knowledge_stale","claim-1:document_absent"],["build","vn:vbpl:9","knowledge_stale","extra:baseline"]]`)
		}},
		{"missing report", func(in *schema3Input) { in.KnowledgeReport = nil }},
		{"unsolicited report", func(in *schema3Input) { in.Profile.KnowledgeSHA256, in.Profile.KnowledgeReportSHA256 = "none", "none" }},
		{"wrong report hash", func(in *schema3Input) { in.Profile.KnowledgeReportSHA256 = strings.Repeat("0", 64) }},
		{"wrong report identity", func(in *schema3Input) {
			mutateSchema3Report(t, in, func(report map[string]any) { report["rel"] = "20990102_1" })
		}},
		{"missing report decisions", func(in *schema3Input) {
			mutateSchema3Report(t, in, func(report map[string]any) { delete(report, "decisions") })
		}},
		{"unknown report field", func(in *schema3Input) {
			mutateSchema3Report(t, in, func(report map[string]any) { report["extra"] = true })
		}},
		{"duplicate report field", func(in *schema3Input) {
			in.KnowledgeReport = bytes.Replace(in.KnowledgeReport, []byte(`"schema":2`), []byte(`"schema":2,"schema":2`), 1)
			in.Profile.KnowledgeReportSHA256 = bareSHA256(in.KnowledgeReport)
		}},
		{"missing cross detector", func(in *schema3Input) { in.Runs = in.Runs[1:] }},
		{"unknown detector spec", func(in *schema3Input) { in.Runs[0].spec.Version++ }},
		{"missing complete observation", func(in *schema3Input) { in.Runs[0].observation.ObservedCompletely = nil }},
		{"wrong selected predecessor", func(in *schema3Input) { in.SelectedPredecessor = "20981230" }},
		{"wrong snapshot recipe", func(in *schema3Input) { in.Snapshot.Recipes["evidence"] = strings.Repeat("0", 64) }},
		{"duplicate decision occurrence", func(in *schema3Input) {
			d := ReviewDecision{ID: "decision-1", Key: hashPrefix + strings.Repeat("a", 64), Fingerprint: hashPrefix + strings.Repeat("b", 64), Semantics: 1, FirstRel: "20990101_1"}
			other := d
			other.ID = "decision-2"
			setSchema3Decisions(t, in, []ReviewDecision{d, other})
		}},
		{"unaccepted blocking finding", func(in *schema3Input) { setSchema3Decisions(t, in, []ReviewDecision{}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode := "observe"
			if tc.name == "unaccepted blocking finding" {
				mode = "enforce"
			}
			in, _, _ := syntheticSchema3Input(t, mode)
			tc.change(&in)
			if _, err := produceSchema3(in); err == nil {
				t.Fatal("incomplete schema 3 inputs accepted")
			}
		})
	}
}

func TestSchema3ProducerRequiresVerifiedPredecessor(t *testing.T) {
	in, _, _ := syntheticSchema3Input(t, "observe")
	in.Previous.FindingsSHA256 = strings.Repeat("f", 64)
	if _, err := produceSchema3(in); err == nil {
		t.Fatal("signed absence accepted with a findings digest")
	}
	in.Previous.FindingsSHA256 = "none"
	in.Previous.Findings = nil
	if _, err := produceSchema3(in); err == nil {
		t.Fatal("missing predecessor findings accepted as signed absence")
	}
	in.Previous = nil
	if _, err := produceSchema3(in); err == nil {
		t.Fatal("unavailable predecessor accepted as absence")
	}
}

func TestSchema3RecipeAndRunsRefuseEmptyMigrationList(t *testing.T) {
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{}}
	if got := New(Config{}).Recipe(stage.Snapshot{GapPolicy: policy}); got != "" {
		t.Fatalf("recipe %q for empty migration list", got)
	}
	in, _, _ := syntheticSchema3Input(t, "observe")
	in.Profile.GapPolicy = *policy
	if _, _, err := schema3Runs(in); err == nil {
		t.Fatal("schema 3 runs accepted empty migration list")
	}
}
