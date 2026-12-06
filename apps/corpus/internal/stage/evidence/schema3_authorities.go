package evidence

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/eval"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

type schema3Authorities struct {
	Country, Rel         string
	SelectedPredecessor  string
	Profile              releasechange.GapProfileBinding
	BuildRecord          build.BuildRecord
	Snapshot             stage.Snapshot
	Bindings             Bindings
	KnowledgeReport      []byte
	Inventory            []byte
	Build                artifact.Result
	BuildDir, ReportPath string
}

func bareProofHash(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func committedSchema3Item(inv inventory, name, key, recipe string) (inventoryItem, error) {
	var result inventoryItem
	count := 0
	for _, item := range inv.Items {
		if item.Stage != name || item.ItemKey != key {
			continue
		}
		count++
		if item.State != "done" || item.Path == nil || *item.Path == "" || item.ArtifactSHA256 == nil || !bareProofHash(*item.ArtifactSHA256) ||
			item.InputHash == nil || !bareProofHash(*item.InputHash) || item.RecipeHash == nil || recipe == "" || *item.RecipeHash != recipe {
			return inventoryItem{}, fmt.Errorf("invalid committed %s item", name)
		}
		result = item
	}
	if count != 1 {
		return inventoryItem{}, fmt.Errorf("committed %s item is not unique", name)
	}
	return result, nil
}

func selectedSchema3Predecessor(run stage.Run, report evaluation.Report) (string, error) {
	decision, lock := run.Snapshot.PreviousReport, run.Snapshot.LockedPredecessor
	if decision == nil || lock == nil || lock.ReportSHA256 != decision.SHA256 {
		return "", fmt.Errorf("missing frozen predecessor decision or lock")
	}
	compared, err := report.ComparedRelease()
	if err != nil {
		return "", fmt.Errorf("selected report predecessor: %w", err)
	}
	if decision.None() {
		if compared != nil || lock.Release != "none" || lock.IdentitySHA256 != "none" {
			return "", fmt.Errorf("selected report differs from absent predecessor")
		}
		return "none", nil
	}
	if !bareProofHash(decision.SHA256) || compared == nil || compared.Country != run.Country || compared.Rel != lock.Release || compared.ReportSHA256 != decision.SHA256 {
		return "", fmt.Errorf("selected report differs from frozen predecessor")
	}
	return compared.Rel, nil
}

func (s *Stage) prepareSchema3Authorities(ctx context.Context, env stage.Env, run stage.Run) (schema3Authorities, error) {
	if run.Snapshot.GapPolicy == nil {
		return schema3Authorities{}, fmt.Errorf("gap policy is required")
	}
	q := s.querier(env)
	inv, err := readInventory(ctx, q, run.ID)
	if err != nil {
		return schema3Authorities{}, err
	}
	key := itemKey(run)
	buildItem, err := committedSchema3Item(inv, "build", key, run.Snapshot.Recipes["build"])
	if err != nil {
		return schema3Authorities{}, err
	}
	buildDir := env.Artifacts.Abs(*buildItem.Path)
	listed, _, initialBuild, err := artifact.ReadVerifiedMemberBounded(ctx, buildDir, "build.json", *buildItem.ArtifactSHA256, 1<<20, 16<<20)
	if err != nil || !listed {
		return schema3Authorities{}, fmt.Errorf("bounded build record verification failed")
	}
	verifiedBuild, err := s.lookupBuild(ctx, env, q, run)
	if err != nil {
		return schema3Authorities{}, fmt.Errorf("verify committed build: %w", err)
	}
	if verifiedBuild.Path != *buildItem.Path || verifiedBuild.SHA256 != *buildItem.ArtifactSHA256 || verifiedBuild.InputHash != *buildItem.InputHash {
		return schema3Authorities{}, fmt.Errorf("verified build differs from committed item")
	}
	listed, _, buildBytes, err := artifact.ReadVerifiedMemberBounded(ctx, buildDir, "build.json", verifiedBuild.SHA256, 1<<20, 16<<20)
	if err != nil || !listed || !bytes.Equal(initialBuild, buildBytes) {
		return schema3Authorities{}, fmt.Errorf("build record changed during verification")
	}
	var record build.BuildRecord
	if err = json.Unmarshal(buildBytes, &record); err != nil {
		return schema3Authorities{}, fmt.Errorf("decode verified build: %w", err)
	}
	if record.Version != 1 || record.Country != run.Country || record.Rel != run.Rel || record.GapContract == nil ||
		record.BuildInputHash != *buildItem.InputHash || record.BuildRecipeHash != *buildItem.RecipeHash || !bareProofHash(record.Dump.SHA256) {
		return schema3Authorities{}, fmt.Errorf("verified build identity differs from run")
	}
	profile := *record.GapContract
	probe := releasechange.FindingsFile{Schema: 3, GapPolicy: run.Snapshot.GapPolicy, Bindings: releasechange.FindingsBindings{DetectorRegistrySHA256: hashPrefix + profile.DetectorRegistrySHA256, EvidenceRecipeSHA256: hashPrefix + profile.EvidenceRecipeSHA256}}
	if err = releasechange.VerifyGapProfileBinding(profile, run.Snapshot, probe, run.Snapshot.GapPolicy); err != nil {
		return schema3Authorities{}, fmt.Errorf("verify build profile: %w", err)
	}
	knowledgePresent, knowledgeDigest, _, err := artifact.ReadVerifiedMemberBounded(ctx, buildDir, "knowledge.yaml", verifiedBuild.SHA256, 1<<20, 8<<20)
	if err != nil {
		return schema3Authorities{}, fmt.Errorf("verify build knowledge: %w", err)
	}
	reportPresent, reportDigest, knowledgeReport, err := artifact.ReadVerifiedMemberBounded(ctx, buildDir, "knowledge-report.json", verifiedBuild.SHA256, 1<<20, 16<<20)
	if err != nil {
		return schema3Authorities{}, fmt.Errorf("verify build knowledge report: %w", err)
	}
	if knowledgePresent != reportPresent || knowledgePresent && (knowledgeDigest != profile.KnowledgeSHA256 || reportDigest != profile.KnowledgeReportSHA256) ||
		!knowledgePresent && (profile.KnowledgeSHA256 != "none" || profile.KnowledgeReportSHA256 != "none") {
		return schema3Authorities{}, fmt.Errorf("knowledge artifact pair differs from build profile")
	}
	candidate := schema3Input{Country: run.Country, Rel: run.Rel, Profile: profile, KnowledgeReport: knowledgeReport}
	if _, _, _, err = parseSchema3Report(candidate); err != nil {
		return schema3Authorities{}, fmt.Errorf("verify knowledge report: %w", err)
	}
	evalItem, err := committedSchema3Item(inv, "eval", key, run.Snapshot.Recipes["eval"])
	if err != nil {
		return schema3Authorities{}, err
	}
	evalResult := artifact.Result{Path: *evalItem.Path, SHA256: *evalItem.ArtifactSHA256, InputHash: *evalItem.InputHash}
	evalStageItem := stage.Item{Key: key, InputHash: *evalItem.InputHash}
	if s.evalCheck != nil {
		err = s.evalCheck(ctx, env, run, evalStageItem, evalResult)
	} else {
		evaluator := eval.New(eval.Config{Build: s.cfg.Build, Suite: s.cfg.Build.Suite, Embedder: s.cfg.Build.Embedder})
		_, err = evaluator.Resolve(ctx, env, run, evalStageItem, evalResult)
	}
	if err != nil {
		return schema3Authorities{}, fmt.Errorf("verify committed eval: %w", err)
	}
	evalDir := env.Artifacts.Abs(*evalItem.Path)
	reportBytes, frozenInventory, err := eval.ReadVerifiedEvalInputs(ctx, evalDir, *evalItem.ArtifactSHA256)
	if err != nil {
		return schema3Authorities{}, fmt.Errorf("verify selected evaluation inputs: %w", err)
	}
	report, err := evaluation.DecodeReport(reportBytes)
	if err != nil {
		return schema3Authorities{}, fmt.Errorf("decode selected report: %w", err)
	}
	if report.Status != "complete" || report.Country != run.Country || report.Rel != run.Rel || report.ReleaseEligible || report.BuildArtifactSHA256 != verifiedBuild.SHA256 || report.DumpSHA256 != record.Dump.SHA256 {
		return schema3Authorities{}, fmt.Errorf("selected report differs from verified build or run")
	}
	selected, err := selectedSchema3Predecessor(run, report)
	if err != nil {
		return schema3Authorities{}, err
	}
	inventory, err := checkEvalGapInventory(frozenInventory, inv)
	if err != nil {
		return schema3Authorities{}, err
	}
	return schema3Authorities{Country: run.Country, Rel: run.Rel, SelectedPredecessor: selected, Profile: profile, BuildRecord: record, Snapshot: run.Snapshot,
		Bindings:        Bindings{DumpSHA256: hashPrefix + record.Dump.SHA256, BuildArtifactSHA256: hashPrefix + verifiedBuild.SHA256, ReportSHA256: hashPrefix + bareSHA256(reportBytes)},
		KnowledgeReport: knowledgeReport, Inventory: inventory, Build: verifiedBuild, BuildDir: buildDir, ReportPath: filepath.Join(evalDir, "report.json")}, nil
}

func checkSchema3FindingPredecessor(previous *releasechange.VerifiedPredecessor, selected string) error {
	if previous == nil || !previous.Verified() || (previous.State != "signed" && previous.State != "no_previous") || previous.Rel != selected {
		return fmt.Errorf("verified predecessor is unavailable or differs")
	}
	return nil
}

func (s *Stage) composeSchema3Input(ctx context.Context, env stage.Env, run stage.Run, authorities schema3Authorities, previous *releasechange.VerifiedPredecessor) (schema3Input, error) {
	if err := checkSchema3FindingPredecessor(previous, authorities.SelectedPredecessor); err != nil {
		return schema3Input{}, err
	}
	loaded, err := releasechange.LoadVerifiedPredecessor(ctx, env.Artifacts, run)
	if err != nil {
		return schema3Input{}, fmt.Errorf("load committed predecessor: %w", err)
	}
	if !loaded.Verified() || loaded.Proof() != previous.Proof() {
		return schema3Input{}, fmt.Errorf("committed predecessor proof differs")
	}
	fresh, err := s.prepareSchema3Authorities(ctx, env, run)
	if err != nil {
		return schema3Input{}, fmt.Errorf("verify current run authorities: %w", err)
	}
	if !reflect.DeepEqual(fresh, authorities) {
		return schema3Input{}, fmt.Errorf("current run authorities changed before detection")
	}
	findingPrevious, err := loaded.FindingPredecessor()
	if err != nil {
		return schema3Input{}, err
	}
	pool, closePool, err := s.openRelease(ctx, env, run)
	if err != nil {
		return schema3Input{}, fmt.Errorf("open verified release: %w", err)
	}
	defer closePool()
	inputs := frozenInputs{build: authorities.Build, buildDir: authorities.BuildDir, reportPath: authorities.ReportPath}
	runs, err := s.runDetectors(ctx, env, run, inputs, pool)
	if err != nil {
		return schema3Input{}, err
	}
	rechecked, err := releasechange.LoadVerifiedPredecessor(ctx, env.Artifacts, run)
	if err != nil {
		return schema3Input{}, fmt.Errorf("recheck predecessor proof: %w", err)
	}
	if !rechecked.Verified() || rechecked.Proof() != loaded.Proof() {
		return schema3Input{}, fmt.Errorf("committed predecessor proof changed during detection")
	}
	fresh, err = s.prepareSchema3Authorities(ctx, env, run)
	if err != nil {
		return schema3Input{}, fmt.Errorf("recheck current run authorities: %w", err)
	}
	if !reflect.DeepEqual(fresh, authorities) {
		return schema3Input{}, fmt.Errorf("current run authorities changed during detection")
	}
	in := schema3Input{Country: authorities.Country, Rel: authorities.Rel, SelectedPredecessor: authorities.SelectedPredecessor,
		Profile: authorities.Profile, Snapshot: authorities.Snapshot, Bindings: authorities.Bindings,
		KnowledgeReport: authorities.KnowledgeReport, Inventory: authorities.Inventory, Runs: runs, Previous: &findingPrevious}
	if _, _, err = schema3Runs(in); err != nil {
		return schema3Input{}, err
	}
	return in, nil
}
