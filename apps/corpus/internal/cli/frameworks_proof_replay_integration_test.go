//go:build integration && frameworksproof

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"github.com/stretchr/testify/require"
)

func (f *pairFixture) releases(t *testing.T) (*proof.Frozen, []proof.ReplayRelease) {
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
	return frozen, releases
}

func TestRestoredReleases_MatchTheirBindingsVectorsAndPools(t *testing.T) {
	f := newPairFixture(t)
	frozen, releases := f.releases(t)
	require.Len(t, releases, 3)
	runtime := releases[1].LexicalRuntime
	logs := map[string]*proof.VectorLog{}
	rows := make([]proof.PoolRow, 0, len(releases))
	for _, release := range releases {
		rel := release.Binding.Rel
		log := proof.NewVectorLog(rel)
		logs[rel] = log
		err := f.database.Restore(t.Context(), rel, release.Dump, func(ctx context.Context, restored proof.RestoredDatabase) error {
			if err := proof.CheckRestoredRelease(ctx, restored.Conn, f.env.Table, release.Binding); err != nil {
				return err
			}
			row, err := proof.ReadPoolRow(ctx, restored.Conn, f.env.Table, release, runtime)
			if err != nil {
				return err
			}
			rows = append(rows, row)
			engine, closeEngine, err := restored.OpenEngine(ctx)
			if err != nil {
				return err
			}
			defer closeEngine()
			for _, item := range release.Cases {
				if _, _, err = engine.CalibrationSearch(log.Case(ctx, item), item.Question); err != nil {
					return err
				}
			}
			return nil
		})
		require.NoError(t, err, "%s %q", release.Role, pairCauses(err))
	}
	vectors, err := proof.CollectVectorRows(releases, logs)
	require.NoError(t, err)
	require.Len(t, vectors, 9)
	for question, calls := range f.source.calls {
		require.Equal(t, 1, calls, question)
	}
	gates, err := proof.ComparePoolRows(frozen, rows)
	require.NoError(t, err)
	require.Equal(t, []proof.GateResult{
		{Gate: "pools", Key: pairActiveRel + ":" + pairBaselineRel, Pass: true},
		{Gate: "pools", Key: pairBaselineRel + ":" + pairTrialRel, Pass: true},
	}, gates)

	f.refuseOtherBindings(t, releases[0])
	f.refuseChangedCopies(t, releases[0])
	f.requireClean(t)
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
			require.Equal(t, proof.CodeBinding, proof.Code(proof.CheckRestoredRelease(ctx, restored.Conn, f.env.Table, binding)), name)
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
				checked = proof.CheckRestoredRelease(ctx, restored.Conn, f.env.Table, release.Binding)
				return stop
			})
			require.ErrorIs(t, err, stop)
			require.Equal(t, tc.want, proof.Code(checked))
		})
	}
}
