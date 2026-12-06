package evidence

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/eval"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/internal/corpusdb"
	"github.com/jackc/pgx/v5"
)

func (s *Stage) resolveSchema3(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result) (stage.Resolution, error) {
	if item.Key != itemKey(run) {
		return stage.Resolution{}, fmt.Errorf("evidence item identity mismatch")
	}
	previous, err := releasechange.LoadVerifiedPredecessor(ctx, env.Artifacts, run)
	if err != nil {
		return stage.Resolution{}, err
	}
	if previous.State != "signed" {
		return stage.Resolution{}, fmt.Errorf("signed predecessor required for evidence sidecars")
	}
	authorities, err := s.prepareSchema3Authorities(ctx, env, run)
	if err != nil {
		return stage.Resolution{}, err
	}
	input, err := schema3InputHash(authorities, &previous)
	if err != nil {
		return stage.Resolution{}, err
	}
	if input != item.InputHash || input != art.InputHash || art.Path != filepath.Join(stage.EvidenceStage, input+"-"+s.Recipe(run.Snapshot)) {
		return stage.Resolution{}, fmt.Errorf("evidence input or recipe differs")
	}
	dir := env.Artifacts.Abs(art.Path)
	if err = s.verifySchema3Artifact(ctx, env, run, dir, art.SHA256, authorities, previous, true, s.schema3AfterMember); err != nil {
		return stage.Resolution{}, err
	}
	frozenInventory := bytes.Clone(authorities.Inventory)
	return stage.Resolution{LockRunExclusive: true, RunRows: func(ctx context.Context, tx pgx.Tx) error {
		rows, readErr := store.New(tx).ListRunGapsByRun(ctx, run.ID)
		if readErr != nil {
			return fmt.Errorf("read evidence gap inventory: %w", readErr)
		}
		current, encodeErr := eval.EncodeGapInventory(rows)
		if encodeErr != nil {
			return fmt.Errorf("encode evidence gap inventory: %w", encodeErr)
		}
		if !bytes.Equal(current, frozenInventory) {
			return fmt.Errorf("evidence gap inventory changed before commit")
		}
		return nil
	}}, nil
}

func (s *Stage) verifySchema3Artifact(ctx context.Context, env stage.Env, run stage.Run, dir, manifestHash string, authorities schema3Authorities, previous releasechange.VerifiedPredecessor, verifyFinal bool, afterMember func(string) error) error {
	data, sidecars, err := consumeSchema3Artifact(ctx, env, run, dir, manifestHash, authorities, &previous, verifyFinal, afterMember)
	if err != nil {
		return err
	}
	file, err := releasechange.DecodeFindingReview(data)
	if err != nil {
		return err
	}
	expected := authorities.Bindings
	expected.Rel = run.Rel
	expected.DetectorRegistrySHA256 = hashPrefix + authorities.Profile.DetectorRegistrySHA256
	expected.EvidenceRecipeSHA256 = hashPrefix + authorities.Profile.EvidenceRecipeSHA256
	expected.StageGapsSHA256 = hashPrefix + bareSHA256(authorities.Inventory)
	expected.PredecessorRel = previous.Rel
	expected.PredecessorFindingsSHA256 = prefixedOrNone(previous.FindingsSHA256)
	if file.Bindings != expected {
		return fmt.Errorf("findings bindings differ from run")
	}
	rows := make([][4]string, 0, len(file.StageGaps))
	for _, gap := range file.StageGaps {
		rows = append(rows, [4]string{gap.Stage, gap.ItemKey, gap.Kind, gap.Detail})
	}
	inventory, err := json.Marshal(rows)
	if err != nil || !bytes.Equal(inventory, authorities.Inventory) {
		return fmt.Errorf("findings inventory differs from eval")
	}
	if err = releasechange.VerifyGapProfileBinding(authorities.Profile, run.Snapshot, file, run.Snapshot.GapPolicy); err != nil {
		return err
	}
	findingPrevious, err := previous.FindingPredecessor()
	if err != nil {
		return err
	}
	reportInput := schema3Input{Country: run.Country, Rel: run.Rel, Profile: authorities.Profile, KnowledgeReport: authorities.KnowledgeReport}
	records, _, decisions, err := parseSchema3Report(reportInput)
	if err != nil {
		return err
	}
	if err = releasechange.VerifyKnowledgeStaleCoverage(records, file, findingPrevious); err != nil {
		return err
	}
	if err = releasechange.VerifyFindingReview(file, findingPrevious, decisions); err != nil {
		return err
	}
	if authorities.BuildRecord.SchemaVersion >= 9 {
		pool, closePool, openErr := s.openRelease(ctx, env, run)
		if openErr != nil {
			return openErr
		}
		defer closePool()
		stored, readErr := corpusdb.ReadReleaseChanges(ctx, pool, corpusdb.ReleaseChangeLimits(), nil)
		if readErr != nil {
			return projectionReadError(readErr)
		}
		if err = build.CompareProjection(authorities.BuildRecord, sidecars.Projection.Header, stored); err != nil {
			return err
		}
	}
	fresh, err := s.prepareSchema3Authorities(ctx, env, run)
	if err != nil || !reflect.DeepEqual(fresh, authorities) {
		return fmt.Errorf("current authorities changed during resolution")
	}
	checked, err := releasechange.LoadVerifiedPredecessor(ctx, env.Artifacts, run)
	if err != nil || checked.Proof() != previous.Proof() {
		return fmt.Errorf("predecessor changed during resolution")
	}
	return nil
}
