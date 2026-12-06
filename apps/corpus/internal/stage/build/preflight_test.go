package build

import (
	"context"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func TestPreflightBuildCache_NoPreviousAndMissingProof(t *testing.T) {
	previous, err := releasechange.VerifyNoPreviousPredecessor("vn", "20990102_1")
	if err != nil {
		t.Fatal(err)
	}
	proof, lock := previous.Proof(), previous.LockedPredecessor()
	run := stage.Run{Country: "vn", Rel: "20990102_1", Snapshot: stage.Snapshot{GapPolicy: &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}, PredecessorProof: &proof, LockedPredecessor: &lock, PreviousReport: &stage.PreviousReport{SHA256: "none"}}}
	s := New(Config{})
	if err = s.PreflightBuildCache(context.Background(), stage.Env{}, run, stage.Item{}); err != nil {
		t.Fatal(err)
	}
	run.Snapshot.PredecessorProof = nil
	if err = s.PreflightBuildCache(context.Background(), stage.Env{}, run, stage.Item{}); err == nil {
		t.Fatal("missing proof accepted")
	}
}
