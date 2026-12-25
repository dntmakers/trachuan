//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/releaseverify"
)

func decodeFreezeRecord(raw []byte, id string) (Record, Frozen, error) {
	var parsed Frozen
	rec, err := DecodeRecord(raw, id, "freeze", freezeFields, func(fields map[string]json.RawMessage) (Roots, error) {
		f, decodeErr := decodeFrozenFields(id, fields)
		if decodeErr != nil {
			return Roots{}, decodeErr
		}
		parsed = f
		return f.Roots(), nil
	})
	if err != nil {
		return Record{}, Frozen{}, err
	}
	return rec, parsed, nil
}

func decodeFrozenFields(id string, fields map[string]json.RawMessage) (Frozen, error) {
	invalid := fail(CodeInputChanged, errors.New("invalid freeze manifest"))
	pools, err := decodeFrozenPools(fields["pools"])
	if err != nil {
		return Frozen{}, invalid
	}
	baseline, err := decodeFrozenBaseline(fields["baseline"])
	if err != nil {
		return Frozen{}, invalid
	}
	recipes, err := decodeFrozenRecipes(fields["recipes"])
	if err != nil {
		return Frozen{}, invalid
	}
	runtime, err := decodeFrozenRuntime(fields["runtime"])
	if err != nil {
		return Frozen{}, invalid
	}
	fixtures, err := decodeFrozenFixtures(fields["fixtures"])
	if err != nil {
		return Frozen{}, invalid
	}
	holdout, err := decodeFrozenHoldout(fields["holdout"])
	if err != nil {
		return Frozen{}, invalid
	}
	rules, err := decodeFrozenRules(fields["rules"])
	if err != nil {
		return Frozen{}, invalid
	}
	return Frozen{
		ID:       id,
		Pools:    pools,
		Baseline: baseline,
		Recipes:  recipes,
		Runtime:  runtime,
		Fixtures: fixtures,
		Holdout:  holdout,
		Rules:    rules,
	}, nil
}

func decodeFrozenPools(raw json.RawMessage) ([]FrozenPool, error) {
	var items []json.RawMessage
	if err := decodeArray(raw, &items); err != nil || len(items) < 3 {
		return nil, errors.New("invalid pools")
	}
	pools := make([]FrozenPool, 0, len(items))
	for _, item := range items {
		obj, err := closedObject(item, "name", "baseline", "trial", "versions")
		if err != nil {
			return nil, err
		}
		name, ok := decodeString(obj["name"])
		if !ok || !validPoolName(name) {
			return nil, errors.New("invalid pool name")
		}
		base, err := decodeFrozenPoolRelease(obj["baseline"])
		if err != nil {
			return nil, err
		}
		trial, err := decodeFrozenPoolRelease(obj["trial"])
		if err != nil {
			return nil, err
		}
		versions, err := decodeVersions(obj["versions"])
		if err != nil {
			return nil, err
		}
		pools = append(pools, FrozenPool{Name: name, Baseline: base, Trial: trial, Versions: versions})
	}
	return pools, nil
}

func decodeFrozenPoolRelease(raw json.RawMessage) (FrozenPoolRelease, error) {
	obj, err := closedObject(raw, "rel", "mode", "snapshot_sha256")
	if err != nil {
		return FrozenPoolRelease{}, err
	}
	rel, ok := decodeString(obj["rel"])
	mode, modeOK := decodeString(obj["mode"])
	sha, shaOK := decodeString(obj["snapshot_sha256"])
	if !ok || !releaseverify.ValidFrameworksRelease(rel) || !modeOK || !shaOK || !isHex64(sha) {
		return FrozenPoolRelease{}, errors.New("invalid pool release")
	}
	return FrozenPoolRelease{Rel: rel, Mode: mode, SnapshotSHA256: sha}, nil
}

func decodeVersions(raw json.RawMessage) ([][2]string, error) {
	var items []json.RawMessage
	if err := decodeArray(raw, &items); err != nil || len(items) == 0 {
		return nil, errors.New("invalid versions")
	}
	out := make([][2]string, 0, len(items))
	for _, item := range items {
		var pair []json.RawMessage
		if err := decodeArray(item, &pair); err != nil || len(pair) != 2 {
			return nil, errors.New("invalid version pair")
		}
		code, ok1 := decodeString(pair[0])
		ver, ok2 := decodeString(pair[1])
		if !ok1 || !ok2 || code == "" || ver == "" {
			return nil, errors.New("invalid version pair")
		}
		out = append(out, [2]string{code, ver})
	}
	return out, nil
}

func decodeFrozenRecipes(raw json.RawMessage) (map[string]FrozenPoolRecipes, error) {
	pools, err := exactjson.Object(raw)
	if err != nil || len(pools) < 3 {
		return nil, errors.New("invalid recipes")
	}
	out := make(map[string]FrozenPoolRecipes, len(pools))
	for name, entry := range pools {
		obj, objErr := closedObject(entry, "baseline", "trial")
		if objErr != nil {
			return nil, objErr
		}
		base, baseErr := decodeFrozenModeRecipes(obj["baseline"])
		if baseErr != nil {
			return nil, baseErr
		}
		trial, trialErr := decodeFrozenModeRecipes(obj["trial"])
		if trialErr != nil {
			return nil, trialErr
		}
		out[name] = FrozenPoolRecipes{Baseline: base, Trial: trial}
	}
	return out, nil
}

func decodeFrozenModeRecipes(raw json.RawMessage) (FrozenModeRecipes, error) {
	obj, err := closedObject(raw, "steps", "retrieval_draft", "calibration_policy")
	if err != nil {
		return FrozenModeRecipes{}, err
	}
	steps, err := closedObject(obj["steps"], originalSteps...)
	if err != nil {
		return FrozenModeRecipes{}, err
	}
	if !isObject(obj["retrieval_draft"]) {
		return FrozenModeRecipes{}, errors.New("invalid retrieval draft")
	}
	polObj, err := closedObject(obj["calibration_policy"], "name", "pair_version", "public_engine_sha256", "entitled_engine_sha256")
	if err != nil {
		return FrozenModeRecipes{}, err
	}
	name, ok := decodeString(polObj["name"])
	pairVer, verOK := decodeCount(polObj["pair_version"])
	pubSHA, pubOK := decodeString(polObj["public_engine_sha256"])
	if !ok || !verOK || (pairVer != 1 && pairVer != 2) || !pubOK || !isHex64(pubSHA) {
		return FrozenModeRecipes{}, errors.New("invalid calibration policy")
	}
	var entitled *string
	if !bytes.Equal(bytes.TrimSpace(polObj["entitled_engine_sha256"]), []byte("null")) {
		val, strOK := decodeString(polObj["entitled_engine_sha256"])
		if !strOK || !isHex64(val) {
			return FrozenModeRecipes{}, errors.New("invalid entitled calibration hash")
		}
		entitled = &val
	}
	return FrozenModeRecipes{
		Steps:          steps,
		RetrievalDraft: obj["retrieval_draft"],
		CalibrationPolicy: build.ProofCalibrationPolicy{
			Name: name, PairVersion: int(pairVer),
			PublicEngineSHA256: pubSHA, EntitledEngineSHA256: entitled,
		},
	}, nil
}

func decodeFrozenRuntime(raw json.RawMessage) (FrozenRuntime, error) {
	obj, err := closedObject(raw, "executable", "current", "predecessor", "recorded")
	if err != nil {
		return FrozenRuntime{}, err
	}
	exe, err := decodeMember(obj["executable"])
	if err != nil {
		return FrozenRuntime{}, err
	}
	if !isObject(obj["current"]) || !isObject(obj["predecessor"]) {
		return FrozenRuntime{}, errors.New("invalid runtime dense recipe")
	}
	recObj, err := closedObject(obj["recorded"], "two", "eight")
	if err != nil {
		return FrozenRuntime{}, err
	}
	if !isObject(recObj["two"]) || !isObject(recObj["eight"]) {
		return FrozenRuntime{}, errors.New("invalid recorded dense recipe")
	}
	return FrozenRuntime{
		Executable:  exe,
		Current:     obj["current"],
		Predecessor: obj["predecessor"],
		Recorded:    map[string]json.RawMessage{"two": recObj["two"], "eight": recObj["eight"]},
	}, nil
}

func decodeFrozenFixtures(raw json.RawMessage) (FrozenFixtures, error) {
	obj, err := closedObject(raw, "embedded", "free")
	if err != nil {
		return FrozenFixtures{}, err
	}
	embedded, err := decodeMembers(obj["embedded"])
	if err != nil || len(embedded) == 0 {
		return FrozenFixtures{}, errors.New("invalid embedded fixtures")
	}
	free, err := decodeFileBinding(obj["free"])
	if err != nil {
		return FrozenFixtures{}, err
	}
	return FrozenFixtures{Embedded: embedded, Free: free}, nil
}

func decodeFrozenHoldout(raw json.RawMessage) (FrozenHoldout, error) {
	b, err := decodeFileBinding(raw)
	if err != nil {
		return FrozenHoldout{}, err
	}
	return FrozenHoldout(b), nil
}

func decodeFileBinding(raw json.RawMessage) (FrozenFileBinding, error) {
	obj, err := closedObject(raw, "input", "size", "sha256")
	if err != nil {
		return FrozenFileBinding{}, err
	}
	input, ok := decodeString(obj["input"])
	size, sizeOK := decodeCount(obj["size"])
	sha, shaOK := decodeString(obj["sha256"])
	if !ok || !validKey(input) || !sizeOK || !shaOK || !isHex64(sha) {
		return FrozenFileBinding{}, errors.New("invalid file binding")
	}
	return FrozenFileBinding{Input: input, Member: Member{Size: size, SHA256: sha}}, nil
}

func decodeFrozenRules(raw json.RawMessage) (Rules, error) {
	obj, err := closedObject(raw, "version", "callers", "modes", "negative_modes", "release_modes", "limit", "comparisons", "required_gates")
	if err != nil {
		return Rules{}, err
	}
	ver, verOK := decodeCount(obj["version"])
	limit, limitOK := decodeCount(obj["limit"])
	if !verOK || ver <= 0 || !limitOK || limit <= 0 {
		return Rules{}, errors.New("invalid rules numbers")
	}
	callers, err := decodeStringSlice(obj["callers"])
	if err != nil {
		return Rules{}, err
	}
	modes, err := decodeStringSlice(obj["modes"])
	if err != nil {
		return Rules{}, err
	}
	negModes, err := decodeStringSlice(obj["negative_modes"])
	if err != nil {
		return Rules{}, err
	}
	relModesObj, err := closedObject(obj["release_modes"], "baseline", "trial")
	if err != nil {
		return Rules{}, err
	}
	baseMode, bOK := decodeString(relModesObj["baseline"])
	trialMode, tOK := decodeString(relModesObj["trial"])
	if !bOK || !tOK {
		return Rules{}, errors.New("invalid release modes")
	}
	comparisons, err := decodeStringSlice(obj["comparisons"])
	if err != nil {
		return Rules{}, err
	}
	gates, err := decodeStringSlice(obj["required_gates"])
	if err != nil {
		return Rules{}, err
	}
	return Rules{
		Version:       int(ver),
		Callers:       callers,
		Modes:         modes,
		NegativeModes: negModes,
		ReleaseModes:  map[string]string{"baseline": baseMode, "trial": trialMode},
		Limit:         int(limit),
		Comparisons:   comparisons,
		RequiredGates: gates,
	}, nil
}

func decodeArray(raw json.RawMessage, out *[]json.RawMessage) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return errors.New("invalid JSON array")
	}
	return json.Unmarshal(trimmed, out)
}

func decodeStringSlice(raw json.RawMessage) ([]string, error) {
	var items []json.RawMessage
	if err := decodeArray(raw, &items); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		value, ok := decodeString(item)
		if !ok || value == "" || slices.Contains(out, value) {
			return nil, errors.New("invalid string slice")
		}
		out = append(out, value)
	}
	return out, nil
}
