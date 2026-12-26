//go:build frameworksproof

package proof

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
)

func Freeze(ctx context.Context, env Env, pools []Pool) (*Frozen, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validID(env.ID) {
		return nil, fail(CodeUsage, errors.New("invalid proof id"))
	}
	work, err := build.ProofWorkDir(env.Work)
	if err != nil {
		return nil, err
	}
	locks, err := LockProof(work, env.ID)
	if err != nil {
		return nil, err
	}
	defer locks.Close()
	sel, selMember, err := readStagedBaseline(work, env.ID)
	if err != nil {
		return nil, err
	}
	allRels, err := validatePoolSelection(pools, sel)
	if err != nil {
		return nil, err
	}
	if err = locks.LockReleases(allRels); err != nil {
		return nil, err
	}
	rec, frozen, err := assembleFreeze(ctx, work, env, pools, sel, selMember, true)
	if err != nil {
		return nil, err
	}
	raw, err := EncodeRecord(rec)
	if err != nil {
		return nil, err
	}
	if err = Publish(ctx, locks, rec, frozen.Roots(), nil); err != nil {
		return nil, err
	}
	frozen.ID = env.ID
	frozen.ManifestMember = memberOf(raw)
	frozen.Raw = raw
	frozen.Inputs = rec.Inputs
	return &frozen, nil
}

func OpenFrozen(ctx context.Context, env Env, opts VerifyOptions) (*Frozen, *Locks, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if !validID(env.ID) {
		return nil, nil, fail(CodeUsage, errors.New("invalid proof id"))
	}
	work, err := build.ProofWorkDir(env.Work)
	if err != nil {
		return nil, nil, err
	}
	locks, err := LockProof(work, env.ID)
	if err != nil {
		return nil, nil, err
	}
	frozen, err := OpenFrozenLocked(ctx, env, opts, locks)
	if err != nil {
		locks.Close()
		return nil, nil, err
	}
	return frozen, locks, nil
}

func OpenFrozenLocked(ctx context.Context, env Env, opts VerifyOptions, locks *Locks) (*Frozen, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validID(env.ID) {
		return nil, fail(CodeUsage, errors.New("invalid proof id"))
	}
	work, err := build.ProofWorkDir(env.Work)
	if err != nil {
		return nil, err
	}
	if err = locks.verifyProof(work, env.ID); err != nil {
		return nil, err
	}
	raw, _, err := ReadBounded(work, stagePrefix(env.ID, "freeze")+"manifest.json", maxFreezeManifestBytes)
	if err != nil {
		if errors.Is(err, errTooLarge) {
			return nil, fail(CodeInputChanged, err)
		}
		return nil, err
	}
	if err = locks.verifyCommitted(work, env.ID, "freeze", raw); err != nil {
		return nil, err
	}
	rec, stored, err := DecodeFreezeRecord(raw, env.ID)
	if err != nil {
		return nil, err
	}
	if err = locks.LockReleases(stored.ReferencedReleases()); err != nil {
		return nil, drift(err)
	}
	return verifyFreezeDecoded(ctx, work, env, opts, rec, stored, raw)
}

func verifyFreezeDecoded(ctx context.Context, work string, env Env, opts VerifyOptions, rec Record, stored Frozen, raw []byte) (*Frozen, error) {
	if err := checkStageEntries(work, rec); err != nil {
		return nil, err
	}
	if len(rec.Outputs) != 0 {
		return nil, fail(CodeInputChanged, errors.New("unexpected freeze outputs"))
	}
	selKey := "proof/" + env.ID + "/input/baseline.json"
	selExpected, ok := rec.Inputs[selKey]
	if !ok {
		return nil, fail(CodeInputChanged, errors.New("missing baseline selection input"))
	}
	selBytes, err := ReadMember(work, selKey, selExpected, maxBaselineBytes)
	if err != nil {
		if errors.Is(err, errTooLarge) {
			return nil, fail(CodeInputChanged, err)
		}
		return nil, drift(err)
	}
	for key, expected := range rec.Inputs {
		if key == selKey {
			continue
		}
		if verifyErr := VerifyMember(ctx, work, key, expected); verifyErr != nil {
			return nil, drift(verifyErr)
		}
	}
	sel, selMember, err := decodeStagedBaseline(selBytes, selExpected)
	if err != nil {
		return nil, drift(err)
	}
	expectedRec, assembled, err := assembleFreeze(ctx, work, env, stored.PoolSpecs(), sel, selMember, opts.SnapshotOnly)
	if err != nil {
		return nil, drift(err)
	}
	expectedRaw, err := EncodeRecord(expectedRec)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(expectedRaw, raw) {
		return nil, fail(CodeInputChanged, errors.New("freeze drifted"))
	}
	stored.ID = env.ID
	stored.ManifestMember = memberOf(raw)
	stored.Raw = raw
	stored.Inputs = rec.Inputs
	stored.Evidence = assembled.Evidence
	return &stored, nil
}

func assembleFreeze(ctx context.Context, work string, env Env, pools []Pool, sel stagedBaseline, selMember Member, snapshotOnly bool) (Record, Frozen, error) {
	if err := ctx.Err(); err != nil {
		return Record{}, Frozen{}, err
	}
	inputs := map[string]Member{}
	evidence := map[string]FrozenEvidence{}
	if _, err := validatePoolSelection(pools, sel); err != nil {
		return Record{}, Frozen{}, err
	}
	inputs["proof/"+env.ID+"/input/baseline.json"] = selMember
	active, predDense, activeVersions, err := verifyActiveBaseline(ctx, work, env, sel.Active, inputs, evidence)
	if err != nil {
		return Record{}, Frozen{}, err
	}
	recorded := make(map[string]FrozenRecordedRun, 2)
	recordedDense := make(map[string]json.RawMessage, 2)
	recordedVersions := make(map[string][][2]string, 2)
	for _, name := range []string{"two", "eight"} {
		run, dense, versions, recErr := verifyRecordedRun(ctx, work, env, sel.Recorded[name], inputs, evidence)
		if recErr != nil {
			return Record{}, Frozen{}, recErr
		}
		recorded[name], recordedDense[name], recordedVersions[name] = run, dense, versions
	}
	freeKey := "proof/" + env.ID + "/input/free.json"
	freeBytes, freeMember, err := ReadBounded(work, freeKey, maxFixtureBytes)
	if errors.Is(err, errTooLarge) {
		return Record{}, Frozen{}, fail(CodeFreeze, err)
	}
	if err != nil {
		return Record{}, Frozen{}, err
	}
	if len(freeBytes) == 0 {
		return Record{}, Frozen{}, fail(CodeFreeze, errors.New("empty free fixture"))
	}
	if _, err = exactjson.Object(freeBytes); err != nil {
		return Record{}, Frozen{}, fail(CodeFreeze, err)
	}
	inputs[freeKey] = freeMember
	holdoutKey := "proof/" + env.ID + "/input/holdout.json"
	holdoutMember, err := BindFile(ctx, work, holdoutKey)
	if err != nil {
		return Record{}, Frozen{}, err
	}
	if holdoutMember.Size == 0 || holdoutMember.SHA256 == freeMember.SHA256 {
		return Record{}, Frozen{}, fail(CodeFreeze, errors.New("invalid holdout input"))
	}
	inputs[holdoutKey] = holdoutMember
	embedded, err := bindFixtures(env.fixtures())
	if err != nil {
		return Record{}, Frozen{}, err
	}
	exePath, err := env.executable()
	if err != nil {
		return Record{}, Frozen{}, err
	}
	exeMember, err := bindExecutable(exePath)
	if err != nil {
		return Record{}, Frozen{}, err
	}
	currentDense, err := env.dense()
	if err != nil {
		return Record{}, Frozen{}, err
	}
	drafts := make([]poolDraft, 0, len(pools))
	for _, p := range pools {
		d, poolErr := bindPool(ctx, work, env, p, active, snapshotOnly, inputs, evidence)
		if poolErr != nil {
			return Record{}, Frozen{}, poolErr
		}
		if d.goldenSHA == holdoutMember.SHA256 {
			return Record{}, Frozen{}, fail(CodeFreeze, errors.New("holdout overlaps golden input"))
		}
		drafts = append(drafts, d)
	}
	ordered, err := orderPoolChain(drafts, activeVersions, recordedVersions)
	if err != nil {
		return Record{}, Frozen{}, err
	}
	floors := ordered[0].floors
	frozenPools := make([]FrozenPool, 0, len(ordered))
	frozenRecipes := make(map[string]FrozenPoolRecipes, len(ordered))
	frozenPoolInputs := make(map[string]FrozenPoolInputs, len(ordered))
	for _, d := range ordered {
		if d.floors != floors {
			return Record{}, Frozen{}, fail(CodeFreeze, errors.New("floors changed across pools"))
		}
		frozenPools = append(frozenPools, FrozenPool{Name: d.name, Baseline: d.baseline, Trial: d.trial, Versions: d.versions})
		frozenRecipes[d.name] = d.recipes
		frozenPoolInputs[d.name] = d.inputs
	}
	for _, name := range []string{"two", "eight"} {
		if err = matchRecordedRecipes(work, recorded[name], frozenRecipes[name].Baseline.Steps); err != nil {
			return Record{}, Frozen{}, err
		}
	}
	frozen := Frozen{
		ID:    env.ID,
		Pools: frozenPools,
		Baseline: FrozenBaseline{
			Selection: selMember,
			Active:    active,
			Recorded:  recorded,
			Floors:    floors,
			Pools:     frozenPoolInputs,
		},
		Recipes: frozenRecipes,
		Runtime: FrozenRuntime{
			Executable:  exeMember,
			Current:     currentDense,
			Predecessor: predDense,
			Recorded:    recordedDense,
		},
		Fixtures: FrozenFixtures{
			Embedded: embedded,
			Free:     FrozenFileBinding{Input: freeKey, Member: freeMember},
		},
		Holdout: FrozenHoldout{Input: holdoutKey, Member: holdoutMember},
		Rules:   env.rules(),

		Evidence: evidence,
	}
	rec, err := NewFreezeRecord(frozen, inputs)
	if err != nil {
		return Record{}, Frozen{}, err
	}
	return rec, frozen, nil
}

func NewFreezeRecord(f Frozen, inputs map[string]Member) (Record, error) {
	fields, err := encodeFrozenFields(f)
	if err != nil {
		return Record{}, err
	}
	return Record{ID: f.ID, Stage: "freeze", Inputs: inputs, Outputs: map[string]Member{}, Fields: fields}, nil
}

func encodeFrozenFields(f Frozen) (map[string]json.RawMessage, error) {
	values := map[string]any{
		"baseline": f.Baseline,
		"fixtures": f.Fixtures,
		"holdout":  f.Holdout,
		"pools":    f.Pools,
		"recipes":  f.Recipes,
		"rules":    f.Rules,
		"runtime":  f.Runtime,
	}
	fields := make(map[string]json.RawMessage, len(values))
	for name, value := range values {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, fail(CodeInternal, err)
		}
		canonical, err := exactjson.CanonicalJSON(raw)
		if err != nil {
			return nil, fail(CodeInternal, err)
		}
		fields[name] = canonical
	}
	return fields, nil
}
