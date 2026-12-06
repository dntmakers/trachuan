package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/knowledge"
)

func verifyDecisionFixture(t *testing.T, decision releasechange.ReviewDecision) error {
	t.Helper()
	registry, recipe, err := detector.GapProfilePins("observe")
	if err != nil {
		t.Fatal(err)
	}
	specs, err := detector.CheckedGapProfile("observe", registry, recipe)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]releasechange.DetectorCounts{}
	for _, spec := range specs {
		counts[spec.ID] = releasechange.DetectorCounts{Complete: true, Severity: spec.Severity}
	}
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
	file := releasechange.FindingsFile{Schema: 3, GapPolicy: policy, Bindings: releasechange.FindingsBindings{Rel: "20990101_1", DetectorRegistrySHA256: "sha256:" + registry, EvidenceRecipeSHA256: "sha256:" + recipe, PredecessorRel: "none", PredecessorFindingsSHA256: "none"}, Detectors: counts, Findings: []releasechange.Finding{}, New: []string{}, Gone: []string{}, Carried: []string{}, Unmatched: []releasechange.ReviewDecision{decision}}
	previous := releasechange.VerifiedFindingPredecessor{Release: "none", FindingsSHA256: "none", Findings: []releasechange.Finding{}}
	return releasechange.VerifyFindingReview(file, previous, []releasechange.ReviewDecision{decision})
}

func TestKnowledgeReport_OptInDecisionRelease(t *testing.T) {
	for _, tc := range []struct {
		rel   string
		valid bool
	}{{"20990229", false}, {"00000101", false}, {"20990101_0", false}, {"20990101_01", false}, {"20960101_12345678901234567890", true}} {
		t.Run(tc.rel, func(t *testing.T) {
			decision := releasechange.ReviewDecision{ID: "decision-mau", Key: "sha256:" + strings.Repeat("1", 64), Fingerprint: "sha256:" + strings.Repeat("2", 64), Semantics: 1, FirstRel: tc.rel}
			if verifierErr := verifyDecisionFixture(t, decision); (verifierErr == nil) != tc.valid {
				t.Fatalf("verifier error %v", verifierErr)
			}
			path := filepath.Join(realTempDir(t), "knowledge.yaml")
			source := strings.Replace(knowledgeDecision, "20991118_1", tc.rel, 1)
			if err := os.WriteFile(path, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			input, err := ReadKnowledgeForWorker("vn", path)
			if tc.valid {
				if err != nil {
					t.Fatal(err)
				}
				selected, selectErr := input.forMode("vn", true)
				if selectErr != nil {
					t.Fatal(selectErr)
				}
				data, encodeErr := encodeKnowledgeReport("vn", "20990101_1", selected, knowledge.Report{})
				if encodeErr != nil || !strings.Contains(string(data), tc.rel) {
					t.Fatalf("report %s err %v", data, encodeErr)
				}
				var emitted struct {
					Decisions [][]any `json:"decisions"`
				}
				if decodeErr := json.Unmarshal(data, &emitted); decodeErr != nil {
					t.Fatal(decodeErr)
				}
				d := emitted.Decisions[0]
				fromReport := releasechange.ReviewDecision{ID: d[0].(string), Key: d[1].(string), Fingerprint: d[2].(string), Semantics: int(d[3].(float64)), FirstRel: d[4].(string)}
				if verifyErr := verifyDecisionFixture(t, fromReport); verifyErr != nil {
					t.Fatal(verifyErr)
				}
				if _, legacyErr := input.forMode("vn", false); legacyErr == nil {
					t.Fatal("legacy accepted wide release")
				}
				if _, planErr := New(Config{Knowledge: input}).Plan(context.Background(), stage.Env{}, stage.Run{Country: "vn"}); planErr == nil || !strings.Contains(planErr.Error(), "first_rel") {
					t.Fatalf("legacy plan error %v", planErr)
				}
			} else if err == nil {
				if _, err = input.forMode("vn", true); err == nil {
					t.Fatal("accepted invalid release")
				}
				if _, planErr := New(Config{Knowledge: input}).Plan(context.Background(), stage.Env{}, stage.Run{Country: "vn", Snapshot: stage.Snapshot{GapPolicy: &stage.GapPolicy{}}}); planErr == nil || !strings.Contains(planErr.Error(), "first_rel") {
					t.Fatalf("opt-in plan error %v", planErr)
				}
				if _, err = encodeKnowledgeReport("vn", "20990101_1", input, knowledge.Report{}); err == nil {
					t.Fatal("writer accepted invalid release")
				}
			}
		})
	}
}

func TestKnowledgeReport_DecisionsAreFrozenWithoutReasons(t *testing.T) {
	input := knowledgeInputFile(t, knowledgeDecision)
	data, err := encodeKnowledgeReport("vn", "20990101_1", input, knowledge.Report{})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Schema          int     `json:"schema"`
		Country         string  `json:"country"`
		Rel             string  `json:"rel"`
		KnowledgeSHA256 string  `json:"knowledge_sha256"`
		Records         []any   `json:"records"`
		Decisions       [][]any `json:"decisions"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Schema != 2 || got.Country != "vn" || got.Rel != "20990101_1" || got.KnowledgeSHA256 != input.hash || got.Records == nil || len(got.Decisions) != 1 || len(got.Decisions[0]) != 5 || got.Decisions[0][0] != "decision-mau" || strings.Contains(string(data), "Why it needs no change") {
		t.Fatalf("report = %s", data)
	}
	input.hash = strings.Repeat("0", 64)
	if _, err := encodeKnowledgeReport("vn", "20990101_1", input, knowledge.Report{}); err == nil {
		t.Fatal("accepted mismatched input hash")
	}
}

func TestKnowledgeReport_VerifiedMemberPair(t *testing.T) {
	input := knowledgeInputFile(t, knowledgeDecision)
	data, err := encodeKnowledgeReport("vn", "20990101_1", input, knowledge.Report{})
	if err != nil {
		t.Fatal(err)
	}
	store := artifact.Store{Root: realTempDir(t)}
	result, err := store.Publish(context.Background(), "build", strings.Repeat("a", 64), strings.Repeat("b", 64), func(dir string) error {
		if writeErr := os.WriteFile(filepath.Join(dir, knowledgeFileName), input.data, 0600); writeErr != nil {
			return writeErr
		}
		return os.WriteFile(filepath.Join(dir, knowledgeReportName), data, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := store.Abs(result.Path)
	kh, rh, err := knowledgeVerifiedHashes(context.Background(), "vn", "20990101_1", dir, result.SHA256)
	if err != nil || kh != input.hash || rh != hashBytes(data) {
		t.Fatalf("hashes %s %s error %v", kh, rh, err)
	}
	if err = os.WriteFile(filepath.Join(dir, knowledgeReportName), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = knowledgeVerifiedHashes(context.Background(), "vn", "20990101_1", dir, result.SHA256); err == nil {
		t.Fatal("accepted altered report member")
	}
}

func TestKnowledgeReport_OptInArtifactPair(t *testing.T) {
	dir := realTempDir(t)
	kh, rh, err := knowledgeOptInHashes("vn", "20990101_1", dir)
	if err != nil || kh != "" || rh != "" {
		t.Fatalf("empty pair: %q %q %v", kh, rh, err)
	}
	input := knowledgeInputFile(t, knowledgeDecision)
	data, err := encodeKnowledgeReport("vn", "20990101_1", input, knowledge.Report{})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, knowledgeReportName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = knowledgeOptInHashes("vn", "20990101_1", dir); err == nil {
		t.Fatal("accepted report without input")
	}
	if err = os.WriteFile(filepath.Join(dir, knowledgeFileName), input.data, 0600); err != nil {
		t.Fatal(err)
	}
	kh, rh, err = knowledgeOptInHashes("vn", "20990101_1", dir)
	if err != nil || kh != input.hash || rh != hashBytes(data) {
		t.Fatalf("pair: %q %q %v", kh, rh, err)
	}
	if err = os.Remove(filepath.Join(dir, knowledgeReportName)); err != nil {
		t.Fatal(err)
	}
	if _, _, err = knowledgeOptInHashes("vn", "20990101_1", dir); err == nil {
		t.Fatal("accepted input without report")
	}
}

func TestKnowledgeReport_VerificationRejectsPartialAndChangedReport(t *testing.T) {
	input := knowledgeInputFile(t, knowledgeDecision)
	data, err := encodeKnowledgeReport("vn", "20990101_1", input, knowledge.Report{})
	if err != nil {
		t.Fatal(err)
	}
	dir := realTempDir(t)
	if err = os.WriteFile(filepath.Join(dir, knowledgeFileName), input.data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = verifyKnowledgeReport("vn", "20990101_1", dir); err == nil {
		t.Fatal("accepted missing report")
	}
	if err = os.WriteFile(filepath.Join(dir, knowledgeReportName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = verifyKnowledgeReport("vn", "20990101_1", dir); err != nil {
		t.Fatal(err)
	}
	for _, altered := range []string{strings.Replace(string(data), input.hash, strings.Repeat("0", 64), 1), strings.Replace(string(data), `"decisions":[`, `"extra":1,"decisions":[`, 1), strings.Replace(string(data), `"records":[]`, `"records":null`, 1)} {
		if err = os.WriteFile(filepath.Join(dir, knowledgeReportName), []byte(altered), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = verifyKnowledgeReport("vn", "20990101_1", dir); err == nil {
			t.Fatalf("accepted %s", altered)
		}
	}
}
