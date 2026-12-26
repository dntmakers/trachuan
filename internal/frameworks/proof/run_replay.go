//go:build frameworksproof

package proof

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/evaluate"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/serve"
)

func ReplayRestored(ctx context.Context, restored RestoredDatabase, table parse.Table, release ReplayRelease, runtime map[string]string, use func(context.Context, *serve.Engine, ReleaseReplay) error) error {
	if err := CheckRestoredRelease(ctx, restored.Conn, table, release.Binding); err != nil {
		return err
	}
	replay := ReleaseReplay{Release: release, Vectors: NewVectorLog(release.Binding.Rel)}
	var err error
	if replay.Pool, err = ReadPoolRow(ctx, restored.Conn, table, release, runtime); err != nil {
		return err
	}
	if replay.Former, err = ReadFormerPool(ctx, restored.Conn, table, release.Binding.Rel); err != nil {
		return err
	}
	engine, closeEngine, err := restored.OpenEngine(ctx)
	if err != nil {
		return restoredFailure(ctx, err)
	}
	defer closeEngine()
	if replay.Scored, err = evaluate.ScoreProofCases(ctx, engine, release.Cases, release.Controls, replay.Vectors.Case); err != nil {
		return restoredFailure(ctx, err)
	}
	if err = checkScored(release.Cases, replay.Scored); err != nil {
		return err
	}
	return use(ctx, engine, replay)
}
