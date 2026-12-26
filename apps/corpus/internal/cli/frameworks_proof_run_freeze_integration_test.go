//go:build integration && frameworksproof

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/testpg"
	"github.com/stretchr/testify/require"
)

const (
	pairTwoRel   = "20990102"
	pairEightRel = "20990103"
)

var pairPools = []struct {
	name, recorded, baseline, trial string
}{{"base", pairActiveRel, pairBaselineRel, pairTrialRel}, {"two", pairTwoRel, "20990113", "20990114"}, {"eight", pairEightRel, "20990115", "20990116"}}

func (f *pairFixture) input(name string) string {
	return filepath.Join(f.work, "proof", f.id, "input", name)
}

func (f *pairFixture) commitFreeze(t *testing.T) *proof.Frozen {
	t.Helper()
	registry := bytes.NewBuffer(pairRead(t, f.env.Config.RegistryPath))
	growth := proof.GrowthFixture{Embedder: "synthetic"}
	for i, edition := range pairEditions {
		growth.Editions = append(growth.Editions, pairVectors(edition.code, 10+i, i%2*2))
	}
	registries := map[string][]byte{"base": bytes.Clone(registry.Bytes())}
	for i := len(pairEditions); i < len(pairEditions)+8; i++ {
		code := "fw-" + string(rune('a'+i))
		registry.WriteString(f.edition(t, code, "free", i+1))
		growth.Editions = append(growth.Editions, pairVectors(code, 10+i, 30+i))
		if i == len(pairEditions)+1 {
			registries["two"] = bytes.Clone(registry.Bytes())
		}
	}
	registries["eight"] = registry.Bytes()
	active := f.buildActive(t)
	var err error
	f.documents, _, err = proof.NewGrowthEmbedders(growth)
	require.NoError(t, err)
	decoder := json.NewDecoder(bytes.NewReader(pairRead(t, filepath.Join(f.work, pairActiveRel, "build", "build.json"))))
	decoder.UseNumber()
	var built map[string]any
	require.NoError(t, decoder.Decode(&built))
	f.signed["recipes"].(map[string]any)["retrieval"] = built["retrieval_recipe"]

	pools := []proof.Pool{}
	for _, pool := range pairPools {
		pairWrite(t, f.env.Config.RegistryPath, registries[pool.name])
		options := f.options(t).WithPairVerifier(f.verify)
		if pool.recorded != pairActiveRel {
			t.Cleanup(func() {
				for _, name := range f.databases(t) {
					testpg.DropCorpusDatabase(t, f.admin, name, "vn/"+pool.recorded)
				}
			})
			err = build.RunWithOptions(t.Context(), pool.recorded, io.Discard, f.documents, f.database, options, f.database.OpenCalibration)
			require.NoError(t, err, "%q", pairCauses(err))
		}
		for rel, trial := range map[string]bool{pool.baseline: false, pool.trial: true} {
			options.TrialRetrieval4 = trial
			err = build.ProofSnapshot(t.Context(), rel, options)
			require.NoError(t, err, "%q", pairCauses(err))
		}
		pools = append(pools, proof.Pool{Name: pool.name, Baseline: pool.baseline, Trial: pool.trial})
	}
	f.requireClean(t)
	f.locks.Close()

	f.env.Executable = filepath.Join(f.root, "bin", "corpus")
	pairWrite(t, f.env.Executable, []byte("invented executable"))
	pairWrite(t, f.input("baseline.json"), fmt.Appendf(nil, `{"active":{"manifest_sha256":%q,"rel":%q,"sequence":7},"recorded":{"eight":%q,"two":%q}}`, active.ManifestSHA256, pairActiveRel, pairEightRel, pairTwoRel))
	pairWrite(t, f.input("free.json"), []byte(`{"invented":"free"}`))
	pairWrite(t, f.input("holdout.json"), []byte(`{"invented":"holdout"}`))
	frozen, err := proof.Freeze(t.Context(), f.env, pools)
	require.NoError(t, err, "%q", pairCauses(err))
	return frozen
}

func TestNewProofRunSteps_OpensOnlyTheCommittedFreeze(t *testing.T) {
	f := newPairFixture(t)
	committed := f.commitFreeze(t)
	manifest, commit := filepath.Join(f.work, "proof", f.id, "freeze", "manifest.json"), filepath.Join(f.work, "proof", f.id, ".committed-freeze")
	require.Equal(t, committed.Raw, pairRead(t, manifest))
	stop := proof.WithCode(proof.CodeRestore, errors.New("invented"))
	run := func() (reached *proof.Frozen, err error) {
		steps := newProofRunSteps()
		steps.services = func(_ context.Context, _ build.Config, frozen *proof.Frozen) (*proof.RunServices, error) {
			reached = frozen
			return nil, stop
		}
		err = collectProofRun(t.Context(), f.env, steps, func(context.Context, *proof.Locks, proofRunOutput) error {
			t.Error("a stopped run was used")
			return nil
		})
		return reached, err
	}
	opened := func() {
		t.Helper()
		reached, err := run()
		require.ErrorIs(t, err, stop, "%q", pairCauses(err))
		require.Equal(t, committed.Raw, reached.Raw)
		require.Equal(t, committed.ManifestMember, reached.ManifestMember)
		require.Equal(t, committed.ReferencedReleases(), reached.ReferencedReleases())
		require.Len(t, reached.Evidence, 9)
	}
	opened()

	changed := bytes.Replace(committed.Raw, []byte(`"sequence":7`), []byte(`"sequence":8`), 1)
	require.NotEqual(t, committed.Raw, changed)
	for name, files := range map[string]map[string][]byte{
		"manifest":            {manifest: changed},
		"manifest and commit": {manifest: changed, commit: []byte(pairDigest(changed))},
		"commit":              {commit: []byte(pairDigest([]byte("invented")))},
		"staged input":        {f.input("free.json"): []byte(`{"invented":"other"}`)},
		"signed case file":    {filepath.Join(f.work, pairActiveRel, "snapshot", "trachuan", "golden.csv"): append(bytes.Clone(f.golden), '\n')},
	} {
		t.Run(name, func(t *testing.T) {
			for path, data := range files {
				kept := pairRead(t, path)
				pairWrite(t, path, data)
				t.Cleanup(func() { pairWrite(t, path, kept) })
			}
			reached, err := run()
			require.Equal(t, proof.CodeInputChanged, proof.Code(err), "%q", pairCauses(err))
			require.Nil(t, reached)
		})
	}
	opened()
	require.NoError(t, os.Remove(commit))
	reached, err := run()
	require.Equal(t, proof.CodeInputChanged, proof.Code(err))
	require.Nil(t, reached)
}
