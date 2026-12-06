//go:build integration

package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/testpg"
)

func TestBuild_OptInKnowledgeReportAndResolve(t *testing.T) {
	input := knowledgeInputFile(t, knowledgeDecision+knowledgeEffectYAML("effect-stale", "dieu-8", "repeals", knowledgeQuote, "synthetic target", "Tám")+knowledgeRelationYAML("relation-stale", "replaces", knowledgeQuote, "synthetic acting"))
	f := recoverySetupWith(t, func(cfg *Config) { cfg.Knowledge = input }, func(f *loadFixture) {
		if _, err := f.workshop.Exec(context.Background(), `UPDATE run_item SET state='gap',artifact_id=NULL WHERE run_id=$1 AND stage IN ('extract','chunk','embed')`, f.run.ID); err != nil {
			t.Fatal(err)
		}
		f.run.Rel = testpg.ReleaseSuffixed(t)
		if _, err := f.workshop.Exec(context.Background(), `UPDATE run SET rel=$2 WHERE id=$1`, f.run.ID, f.run.Rel); err != nil {
			t.Fatal(err)
		}
		_, recipe, err := detector.GapProfilePins("observe")
		if err != nil {
			t.Fatal(err)
		}
		previous, err := releasechange.VerifyNoPreviousPredecessor(f.run.Country, f.run.Rel)
		if err != nil {
			t.Fatal(err)
		}
		proof, lock := previous.Proof(), previous.LockedPredecessor()
		f.run.Snapshot.GapPolicy = &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
		f.run.Snapshot.ExtractRecordContract = stage.ExtractRecordV1
		if f.run.Snapshot.Recipes == nil {
			f.run.Snapshot.Recipes = map[string]string{}
		}
		f.run.Snapshot.Recipes[stage.EvidenceStage] = recipe
		f.run.Snapshot.PredecessorProof, f.run.Snapshot.LockedPredecessor = &proof, &lock
		f.run.Snapshot.PreviousReport = &stage.PreviousReport{SHA256: "none"}
	})
	dir := f.env.Artifacts.Abs(f.art.Path)
	reportData, err := os.ReadFile(filepath.Join(dir, knowledgeReportName))
	if err != nil {
		t.Fatal(err)
	}
	var report knowledgeReportV2
	if err = json.Unmarshal(reportData, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Records) != 2 || len(report.Decisions) != 1 || report.Records[0].Observation == nil || report.Records[1].Observation == nil {
		t.Fatalf("incomplete knowledge report")
	}
	reportHash, err := verifyKnowledgeReport("vn", f.run.Rel, dir)
	if err != nil {
		t.Fatal(err)
	}
	record, _, err := verifyBuildArtifact(f.env.Artifacts, f.art, f.run, f.cfg)
	if err != nil || record.GapContract == nil || record.GapContract.KnowledgeSHA256 != input.hash || record.GapContract.KnowledgeReportSHA256 != reportHash {
		t.Fatalf("record %+v err %v", record.GapContract, err)
	}
	if _, err = New(f.cfg).Resolve(context.Background(), f.env, f.run, f.item, f.art); err != nil {
		t.Fatal(err)
	}
}

func TestLoad_OptInRejectsInvalidDecisionRelease(t *testing.T) {
	f := fixture(t)
	for _, rel := range []string{"20990229", "00000101", "20990101_0", "20990101_01"} {
		t.Run(rel, func(t *testing.T) {
			input := knowledgeInputFile(t, strings.Replace(knowledgeDecision, "20991118_1", rel, 1))
			_, err := Load(context.Background(), f.corpus, f.inventory(t), f.artifacts, f.recipes, knowledgeCodes, nil, f.asOf(), LoadOptions{Knowledge: input, ObserveKnowledge: true})
			if err == nil {
				t.Fatal("invalid decision release accepted")
			}
		})
	}
}

func TestLoad_OptInKnowledgeReport(t *testing.T) {
	f := fixture(t)
	knowledgeDocuments(t, f, false)
	raw := strings.Replace(knowledgeDecision, "20991118_1", "20960101_12345678901234567890", 1) + knowledgeEffectYAML("effect-stale", "dieu-8", "repeals", knowledgeQuote, "older text", "Tám") + knowledgeRelationYAML("relation-stale", "replaces", knowledgeQuote, "older acting text")
	path := filepath.Join(t.TempDir(), "knowledge.yaml")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	input, err := ReadKnowledgeForWorker("vn", path)
	if err != nil {
		t.Fatal(err)
	}
	counts, err := Load(context.Background(), f.corpus, f.inventory(t), f.artifacts, f.recipes, knowledgeCodes, nil, f.asOf(), LoadOptions{Knowledge: input, ObserveKnowledge: true})
	if err != nil {
		t.Fatal(err)
	}
	data, err := encodeKnowledgeReport("vn", f.run.Rel, input, counts.knowledge)
	if err != nil {
		t.Fatal(err)
	}
	var report knowledgeReportV2
	if err = json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Records) != 2 || len(report.Decisions) != 1 {
		t.Fatalf("report = %s", data)
	}
	for _, r := range report.Records {
		if r.Outcome != knowledge.OutcomeStale || r.Observation == nil || r.Reason == nil || *r.Reason != knowledge.ReasonText {
			t.Fatalf("record = %+v", r)
		}
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, knowledgeFileName), input.data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, knowledgeReportName), data, 0600); err != nil {
		t.Fatal(err)
	}
	if hash, e := verifyKnowledgeReport("vn", f.run.Rel, dir); e != nil || hash != hashBytes(data) {
		t.Fatalf("hash %s error %v", hash, e)
	}
	tampered := strings.Replace(string(data), `"reason":"text"`, `"reason":"heading"`, 1)
	if err = os.WriteFile(filepath.Join(dir, knowledgeReportName), []byte(tampered), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = verifyKnowledgeReport("vn", f.run.Rel, dir); err == nil {
		t.Fatal("accepted altered reason")
	}
}
