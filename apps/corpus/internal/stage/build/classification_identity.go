package build

import (
	"context"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/classify"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func (s *Stage) frozenInputHash(run stage.Run, inv Inventory, correction correctionInput) string {
	base := withClassificationSet(s.inputHash(run.Country, run.Rel, inv, correction), run.Snapshot.ClassificationSetSHA256)
	lock := stage.LockedPredecessor{Release: stage.NoPreviousReport, IdentitySHA256: stage.NoPreviousReport}
	if run.Snapshot.LockedPredecessor != nil {
		lock = *run.Snapshot.LockedPredecessor
	}
	return withPredecessorProof(withGapInput(predecessorInputHash(base, lock), run.Snapshot), run.Snapshot)
}

func withPredecessorProof(input string, snapshot stage.Snapshot) string {
	if snapshot.GapPolicy == nil {
		return input
	}
	if snapshot.PredecessorProof == nil {
		return ""
	}
	return releasechange.PredecessorProofInputHash(input, snapshot.PredecessorProof.State, snapshot.PredecessorProof.ArtifactSHA256)
}

func withClassificationSet(input, selection string) string {
	if selection == "" {
		return input
	}
	return stage.RecipeHash("build-classification-set", "1", input, selection)
}

func readBuildClassification(ctx context.Context, store artifact.Store, run stage.Run, taxonomyVersion string) (*classify.ClassificationSet, error) {
	if run.Snapshot.ClassificationSetSHA256 == "" {
		return nil, nil
	}
	set, err := classify.ReadClassificationSet(ctx, store, run.Snapshot.ClassificationSetSHA256, run.Country, taxonomyVersion)
	if err != nil {
		return nil, err
	}
	return &set, nil
}
