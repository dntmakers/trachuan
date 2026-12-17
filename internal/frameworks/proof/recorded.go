//go:build frameworksproof

package proof

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/downstream"
)

func verifyRecordedRun(ctx context.Context, work, rel string, inputs map[string]Member) (FrozenRecordedRun, json.RawMessage, [][2]string, error) {
	dumpKey := rel + "/build/frameworks.dump"
	buildKey := rel + "/build/build.json"
	reportKey := rel + "/evaluate/report.json"
	identityKey := rel + "/evaluate/identity.jsonl"
	goldenKey := rel + "/snapshot/trachuan/golden.csv"
	dumpMember, err := BindFile(ctx, work, dumpKey)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if dumpMember.Size == 0 {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, errors.New("empty recorded dump"))
	}
	buildBytes, buildMember, err := ReadBounded(work, buildKey, maxManifestBytes)
	if errors.Is(err, errTooLarge) {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, err)
	}
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	info, err := build.ReadProofBuild(buildBytes)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if info.RecipeVersion != 2 || info.DumpSHA256 != dumpMember.SHA256 || info.DumpSize != dumpMember.Size {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, errors.New("recorded build mismatch"))
	}
	reportBytes, reportMember, err := ReadBounded(work, reportKey, build.MaxPreviousReportBytes)
	if errors.Is(err, errTooLarge) {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, err)
	}
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if _, err = exactjson.Object(reportBytes); err != nil {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, err)
	}
	identityBytes, identityMember, err := ReadBounded(work, identityKey, build.MaxPreviousIdentityBytes)
	if errors.Is(err, errTooLarge) {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, err)
	}
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if identityMember.SHA256 != info.IdentitySHA256 {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, errors.New("recorded identity mismatch"))
	}
	versions, err := readIdentityVersions(identityBytes, rel)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	goldenMember, err := BindFile(ctx, work, goldenKey)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if goldenMember.Size == 0 {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, errors.New("empty recorded golden file"))
	}
	manifests := make(map[string]Member, len(originalSteps))
	for _, step := range originalSteps {
		key := rel + "/" + step + "/manifest.json"
		raw, member, readErr := ReadBounded(work, key, maxManifestBytes)
		if errors.Is(readErr, errTooLarge) {
			return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, readErr)
		}
		if readErr != nil {
			return FrozenRecordedRun{}, nil, nil, readErr
		}
		if _, objErr := exactjson.Object(raw); objErr != nil {
			return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, objErr)
		}
		manifests[step] = member
		inputs[key] = member
	}
	inputs[dumpKey] = dumpMember
	inputs[buildKey] = buildMember
	inputs[reportKey] = reportMember
	inputs[identityKey] = identityMember
	inputs[goldenKey] = goldenMember
	return FrozenRecordedRun{
		Rel:       rel,
		Dump:      dumpMember,
		Build:     buildMember,
		Report:    reportMember,
		Identity:  identityMember,
		Golden:    goldenMember,
		Manifests: manifests,
	}, info.Dense, versions, nil
}

func readIdentityVersions(raw []byte, rel string) ([][2]string, error) {
	id, err := downstream.ReadIdentity(bytes.NewReader(raw))
	if err != nil {
		return nil, fail(CodeBinding, err)
	}
	if id.Header.Rel != rel || len(id.Versions) == 0 {
		return nil, fail(CodeBinding, errors.New("invalid identity membership"))
	}
	versions := make([][2]string, 0, len(id.Versions))
	for _, v := range id.Versions {
		versions = append(versions, [2]string{v.ID.Code, v.ID.Version})
	}
	slices.SortFunc(versions, compareVersion)
	for i := 1; i < len(versions); i++ {
		if versions[i] == versions[i-1] {
			return nil, fail(CodeBinding, errors.New("duplicate identity version"))
		}
	}
	return versions, nil
}

func compareVersion(a, b [2]string) int {
	return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
}

func strictSubset(a, b [][2]string) bool {
	if len(a) >= len(b) {
		return false
	}
	j := 0
	for _, item := range a {
		for j < len(b) && compareVersion(b[j], item) < 0 {
			j++
		}
		if j == len(b) || b[j] != item {
			return false
		}
		j++
	}
	return true
}

func equalVersions(a, b [][2]string) bool { return slices.Equal(a, b) }
