//go:build integration && frameworksproof

package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"github.com/stretchr/testify/require"
)

func TestCollectProofRun_PublishesOneCompleteRun(t *testing.T) {
	f := newPairFixture(t)
	frozen := f.signedFreeze(t)
	manifest := []byte(`{"invented":"freeze"}`)
	frozen.ManifestMember = proof.Member{Size: int64(len(manifest)), SHA256: pairDigest(manifest)}
	frozen.Baseline.Active.Golden = proof.Member{Size: int64(len(f.golden)), SHA256: pairDigest(f.golden)}
	stage := filepath.Join(f.work, "proof", f.id)
	pairWrite(t, filepath.Join(stage, "freeze", "manifest.json"), manifest)
	f.requireClean(t)
	f.locks.Close()

	steps := newProofRunSteps()
	steps.open = func(_ context.Context, _ proof.Env, _ proof.VerifyOptions, locks *proof.Locks) (*proof.Frozen, error) {
		return frozen, locks.LockReleases(frozen.ReferencedReleases())
	}
	steps.services = func(ctx context.Context, _ build.Config, frozen *proof.Frozen) (*proof.RunServices, error) {
		return proof.OpenRunServices(ctx, frozen, f.source, proofDocumentEmbedder{f.documents})
	}
	var gates []proof.GateResult
	err := collectProofRun(t.Context(), f.env, steps, func(ctx context.Context, locks *proof.Locks, output proofRunOutput) error {
		require.Empty(t, f.databases(t))
		require.NoError(t, json.Unmarshal(output.Record.Fields["gates"], &gates))
		return proof.Publish(ctx, locks, output.Record, output.roots, output.Files)
	})
	require.Equal(t, proof.CodeEvidence, proof.Code(err), "%q", pairCauses(err))

	keys := []string{}
	for _, gate := range gates {
		require.True(t, gate.Pass, "%+v", gate)
		keys = append(keys, gate.Gate+" "+gate.Key)
	}
	rebuilt, pair, signed := pairActiveRel+":"+pairBaselineRel, pairBaselineRel+":"+pairTrialRel, pairActiveRel+":"+pairTrialRel
	require.Equal(t, []string{
		"pools " + rebuilt, "pools " + pair,
		"replay " + pairActiveRel, "replay " + pairBaselineRel, "replay " + pairTrialRel, "replay " + rebuilt,
		"free_only_parity base", "comparisons " + pair, "comparisons " + signed, "retention " + pairTrialRel,
	}, keys)
	for question, calls := range f.source.calls {
		require.Equal(t, 1, calls, question)
	}
	names := []string{}
	entries, err := filepath.Glob(filepath.Join(stage, "run", "*"))
	require.NoError(t, err)
	for _, entry := range entries {
		names = append(names, filepath.Base(entry))
	}
	slices.Sort(names)
	require.Equal(t, []string{"comparisons.jsonl", "manifest.json", "outcomes.jsonl", "pools.jsonl", "retention.jsonl", "vectors.jsonl"}, names)
	require.Empty(t, f.databases(t))
	locks, err := proof.LockProof(f.work, f.id)
	require.NoError(t, err)
	locks.Close()
}
