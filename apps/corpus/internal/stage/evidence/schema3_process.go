package evidence

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func (s *Stage) loadSchema3Members(ctx context.Context, env stage.Env, run stage.Run, authorities schema3Authorities) (members, error) {
	inv, err := build.LoadInventory(ctx, s.querier(env), run, "relate")
	if err != nil {
		return members{}, fmt.Errorf("load membership inventory: %w", err)
	}
	return membersFrom(inv, authorities.BuildRecord.IdentityInventoryHash)
}

func (s *Stage) processSchema3(ctx context.Context, env stage.Env, run stage.Run, item stage.Item) (stage.Output, error) {
	if item.Key != itemKey(run) {
		return stage.Output{}, fmt.Errorf("evidence item identity mismatch")
	}
	previous, err := releasechange.LoadVerifiedPredecessor(ctx, env.Artifacts, run)
	if err != nil {
		return stage.Output{}, err
	}
	if previous.State != "signed" {
		return stage.Output{}, fmt.Errorf("signed predecessor required for evidence sidecars")
	}
	authorities, err := s.prepareSchema3Authorities(ctx, env, run)
	if err != nil {
		return stage.Output{}, err
	}
	inputHash, err := schema3InputHash(authorities, &previous)
	if err != nil {
		return stage.Output{}, err
	}
	if item.InputHash != inputHash {
		return stage.Output{}, fmt.Errorf("evidence item input differs")
	}
	input, err := s.composeSchema3Input(ctx, env, run, authorities, &previous)
	if err != nil {
		return stage.Output{}, err
	}
	findings, err := produceSchema3(input)
	if err != nil {
		return stage.Output{}, err
	}
	currentMembers, err := s.loadSchema3Members(ctx, env, run, authorities)
	if err != nil {
		return stage.Output{}, err
	}
	pool, closePool, err := s.openRelease(ctx, env, run)
	if err != nil {
		return stage.Output{}, err
	}
	defer closePool()
	result, err := env.Artifacts.PublishBoundedValidated(ctx, stage.EvidenceStage, inputHash, s.Recipe(run.Snapshot), schema3EvidenceManifestLimit, schema3MemberLimits(), func(dir string) error {
		if writeErr := os.WriteFile(filepath.Join(dir, findingsFile), findings, 0600); writeErr != nil {
			return writeErr
		}
		if writeErr := writeSchema3Sidecars(ctx, env, run, dir, authorities, &previous, currentMembers, s.summaryFor(pool)); writeErr != nil {
			return writeErr
		}
		fresh, verifyErr := s.prepareSchema3Authorities(ctx, env, run)
		if verifyErr != nil || !reflect.DeepEqual(fresh, authorities) {
			return fmt.Errorf("current authorities changed before publication")
		}
		checked, verifyErr := releasechange.LoadVerifiedPredecessor(ctx, env.Artifacts, run)
		if verifyErr != nil || checked.Proof() != previous.Proof() {
			return fmt.Errorf("predecessor changed before publication")
		}
		return nil
	}, func(dir, manifestHash string) error {
		return s.verifySchema3Artifact(ctx, env, run, dir, manifestHash, authorities, previous, false, nil)
	})
	if err != nil {
		return stage.Output{}, err
	}
	return stage.Output{Artifact: &result, State: "done"}, nil
}
