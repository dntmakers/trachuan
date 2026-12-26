//go:build integration && frameworksproof

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

func (f *pairFixture) releases(t *testing.T) (*proof.Frozen, []proof.BuiltPair, []proof.ReplayRelease) {
	t.Helper()
	frozen := f.freeze(t, f.buildActive(t))
	base := filepath.Join(f.work, pairActiveRel)
	reportRaw := pairRead(t, filepath.Join(base, "evaluate", "report.json"))
	run, err := build.ReadProofSignedCases(f.golden, reportRaw)
	require.NoError(t, err)
	built := bytes.ReplaceAll(pairRead(t, filepath.Join(base, "build", "build.json")), []byte(`"golang.org/x/text":""`), []byte(`"golang.org/x/text":"invented"`))
	signed, err := build.ReadProofSignedBuild(built, pairRead(t, filepath.Join(base, "build", "identity.jsonl")))
	require.NoError(t, err, "%q", pairCauses(err))
	frozen.Evidence[pairActiveRel] = proof.FrozenEvidence{Cases: run.Cases, Report: &run.Report, ReportRaw: reportRaw, Golden: f.golden,
		Controls: signed.Controls, RetrievalRecipe: signed.RetrievalRecipe, LexicalRuntime: signed.LexicalRuntime}

	require.NoError(t, f.locks.LockReleases(frozen.ReferencedReleases()))
	services, err := proof.OpenRunServices(t.Context(), frozen, f.source, proofDocumentEmbedder{f.documents})
	require.NoError(t, err)
	f.database, err = newProofRunDatabase(f.session, f.env.Config, f.env.Table, services)
	require.NoError(t, err)
	pairs, err := proof.BuildPairs(t.Context(), f.env, frozen, f.locks, services, f.database)
	require.NoError(t, err, "%q", pairCauses(err))
	releases, err := proof.ReplayReleases(frozen, pairs)
	require.NoError(t, err)
	for i := range releases {
		releases[i].LexicalRuntime = map[string]string{"go": releases[i].LexicalRuntime["go"], "golang.org/x/text": "invented"}
	}
	return frozen, pairs, releases
}

func TestReplayRestored_ReproducesEveryRelease(t *testing.T) {
	f := newPairFixture(t)
	frozen, pairs, releases := f.releases(t)
	require.Len(t, releases, 3)
	signed, baseline, trial := releases[0], releases[1], releases[2]
	replays := []proof.ReleaseReplay{}
	var parity proof.GateResult
	require.NoError(t, f.replay(t, signed, baseline.LexicalRuntime, func(_ context.Context, _ *serve.Engine, replay proof.ReleaseReplay) error {
		replays = append(replays, replay)
		return nil
	}))
	require.NoError(t, f.replay(t, baseline, baseline.LexicalRuntime, func(ctx context.Context, two *serve.Engine, before proof.ReleaseReplay) error {
		return f.replay(t, trial, baseline.LexicalRuntime, func(_ context.Context, four *serve.Engine, after proof.ReleaseReplay) error {
			replays = append(replays, before, after)
			var err error
			parity, err = proof.FreeOnlyParity(ctx, "base", baseline.Cases,
				proof.ParitySide{Engine: two, Vectors: before.Vectors, Public: pairs[0].Baseline.Run.Public},
				proof.ParitySide{Engine: four, Vectors: after.Vectors, Public: pairs[0].Trial.Run.Public})
			return err
		})
	}))
	require.Equal(t, proof.GateResult{Gate: "free_only_parity", Key: "base", Pass: true}, parity)
	f.requireReplayEvidence(t, frozen, releases, replays)
	f.stopAtTheServeTimeLimit(t, signed)
	f.refuseOtherBindings(t, signed)
	f.refuseChangedCopies(t, signed)
	f.requireClean(t)
}

func (f *pairFixture) replay(t *testing.T, release proof.ReplayRelease, runtime map[string]string, use func(context.Context, *serve.Engine, proof.ReleaseReplay) error) error {
	t.Helper()
	err := f.database.Restore(t.Context(), release.Binding.Rel, release.Dump, func(ctx context.Context, restored proof.RestoredDatabase) error {
		return proof.ReplayRestored(ctx, restored, f.env.Table, release, runtime, use)
	})
	if err != nil {
		t.Logf("%s %q", release.Role, pairCauses(err))
	}
	return err
}

func (f *pairFixture) requireReplayEvidence(t *testing.T, frozen *proof.Frozen, releases []proof.ReplayRelease, replays []proof.ReleaseReplay) {
	t.Helper()
	require.Len(t, replays, 3)
	logs := map[string]*proof.VectorLog{}
	pools, outcomes := []proof.PoolRow{}, []proof.OutcomeRow{}
	for _, replay := range replays {
		rel := replay.Release.Binding.Rel
		logs[rel] = replay.Vectors
		pools = append(pools, replay.Pool)
		rows, err := proof.NewOutcomeRows(replay.Release, replay.Scored)
		require.NoError(t, err)
		outcomes = append(outcomes, rows...)
		require.Equal(t, rel, replay.Former.Release)
		require.Len(t, replay.Former.Versions, 3)
		for _, version := range replay.Former.Versions {
			require.Len(t, version.Controls, 2)
			require.False(t, version.CISBenchmark)
			require.Nil(t, version.Released)
		}
	}
	vectors, err := proof.CollectVectorRows(releases, logs)
	require.NoError(t, err)
	require.Len(t, vectors, 9)
	for question, calls := range f.source.calls {
		require.Equal(t, 1, calls, question)
	}
	encoded, err := proof.EncodeOutcomes(outcomes)
	require.NoError(t, err)
	decoded, err := proof.DecodeOutcomes(bytes.NewReader(encoded), releases)
	require.NoError(t, err)
	require.Len(t, decoded, 9)
	rebuilt, pair := pairActiveRel+":"+pairBaselineRel, pairBaselineRel+":"+pairTrialRel
	gates, err := proof.ComparePoolRows(frozen, pools)
	require.NoError(t, err)
	require.Equal(t, []proof.GateResult{{Gate: "pools", Key: rebuilt, Pass: true}, {Gate: "pools", Key: pair, Pass: true}}, gates)
	gates, err = proof.ReconcileReplays(frozen, replays)
	require.NoError(t, err)
	require.Equal(t, []proof.GateResult{
		{Gate: "replay", Key: pairActiveRel, Pass: true}, {Gate: "replay", Key: pairBaselineRel, Pass: true},
		{Gate: "replay", Key: pairTrialRel, Pass: true}, {Gate: "replay", Key: rebuilt, Pass: true},
	}, gates)
}

type lateQuery struct{ retrieval.Embedder }

func (q lateQuery) Embed(ctx context.Context, text string) (embedding.Vector, error) {
	vector, err := q.Embedder.Embed(ctx, text)
	<-ctx.Done()
	return vector, err
}

func (f *pairFixture) stopAtTheServeTimeLimit(t *testing.T, release proof.ReplayRelease) {
	t.Helper()
	query := f.database.query
	f.database.query = lateQuery{query}
	defer func() { f.database.query = query }()
	err := f.replay(t, release, release.LexicalRuntime, func(context.Context, *serve.Engine, proof.ReleaseReplay) error {
		t.Error("a timed out search was scored")
		return nil
	})
	require.Equal(t, proof.CodeRestore, proof.Code(err))
	require.NoError(t, t.Context().Err())
}

func (f *pairFixture) replayUnused(ctx context.Context, t *testing.T, restored proof.RestoredDatabase, release proof.ReplayRelease) error {
	t.Helper()
	open := restored.OpenEngine
	restored.OpenEngine = func(ctx context.Context) (*serve.Engine, func(), error) {
		t.Error("a refused copy was opened for scoring")
		return open(ctx)
	}
	return proof.ReplayRestored(ctx, restored, f.env.Table, release, release.LexicalRuntime, func(context.Context, *serve.Engine, proof.ReleaseReplay) error {
		t.Error("a refused copy was used")
		return nil
	})
}

func (f *pairFixture) refuseOtherBindings(t *testing.T, release proof.ReplayRelease) {
	t.Helper()
	require.NoError(t, f.database.Restore(t.Context(), release.Binding.Rel, release.Dump, func(ctx context.Context, restored proof.RestoredDatabase) error {
		for name, change := range map[string]func(*proof.ReleaseBinding){
			"release":          func(b *proof.ReleaseBinding) { b.Rel = pairTrialRel },
			"recipe":           func(b *proof.ReleaseBinding) { b.Recipe = 4 },
			"retrieval recipe": func(b *proof.ReleaseBinding) { b.RetrievalRecipe = json.RawMessage(`{"version":2}`) },
			"identity size":    func(b *proof.ReleaseBinding) { b.Identity.Size++ },
			"identity digest":  func(b *proof.ReleaseBinding) { b.Identity.SHA256 = pairDigest([]byte("other")) },
			"missing step":     func(b *proof.ReleaseBinding) { delete(b.RecipeHashes, "parse") },
			"another step":     func(b *proof.ReleaseBinding) { b.RecipeHashes["parse"] = pairDigest([]byte("other")) },
		} {
			binding := release.Binding
			binding.RecipeHashes = map[string]string{}
			for step, hash := range release.Binding.RecipeHashes {
				binding.RecipeHashes[step] = hash
			}
			change(&binding)
			changed := release
			changed.Binding = binding
			require.Equal(t, proof.CodeBinding, proof.Code(f.replayUnused(ctx, t, restored, changed)), name)
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		require.Equal(t, proof.CodeCancelled, proof.Code(proof.CheckRestoredRelease(cancelled, restored.Conn, f.env.Table, release.Binding)))
		require.Equal(t, proof.CodeInternal, proof.Code(proof.CheckRestoredRelease(ctx, nil, f.env.Table, release.Binding)))
		return proof.CheckRestoredRelease(ctx, restored.Conn, f.env.Table, release.Binding)
	}))
}

func (f *pairFixture) refuseChangedCopies(t *testing.T, release proof.ReplayRelease) {
	t.Helper()
	stop := errors.New("stop")
	for name, tc := range map[string]struct{ statement, want string }{
		"row count":     {`UPDATE release SET control_count=control_count+1`, proof.CodeBinding},
		"schema":        {`ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_text_source_check`, proof.CodeBinding},
		"control title": {`UPDATE control SET title='Changed' WHERE version_id=(SELECT id FROM framework_version WHERE framework_code='fw-c')`, proof.CodeBinding},
		"query failure": {`ALTER TABLE release RENAME TO invented_release`, proof.CodeRestore},
	} {
		t.Run(name, func(t *testing.T) {
			var checked error
			err := f.database.Restore(t.Context(), release.Binding.Rel, release.Dump, func(ctx context.Context, restored proof.RestoredDatabase) error {
				if _, err := restored.Conn.Exec(ctx, tc.statement); err != nil {
					return err
				}
				checked = f.replayUnused(ctx, t, restored, release)
				return stop
			})
			require.ErrorIs(t, err, stop)
			require.Equal(t, tc.want, proof.Code(checked))
		})
	}
}
