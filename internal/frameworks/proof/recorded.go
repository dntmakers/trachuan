//go:build frameworksproof

package proof

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/downstream"
)

func verifyRecordedRun(ctx context.Context, work string, env Env, rel string, inputs map[string]Member, evidence map[string]FrozenEvidence) (FrozenRecordedRun, json.RawMessage, [][2]string, error) {
	dumpKey := rel + "/build/frameworks.dump"
	buildKey := rel + "/build/build.json"
	reportKey := rel + "/evaluate/report.json"
	identityKey := rel + "/evaluate/identity.jsonl"
	goldenKey := rel + "/snapshot/trachuan/golden.csv"
	manifests := make(map[string]Member, len(originalSteps))
	manifestBytes := make(map[string][]byte, len(originalSteps))
	for _, step := range originalSteps {
		key := rel + "/" + step + "/manifest.json"
		raw, member, readErr := ReadBounded(work, key, maxManifestBytes)
		if errors.Is(readErr, errTooLarge) {
			return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, readErr)
		}
		if readErr != nil {
			return FrozenRecordedRun{}, nil, nil, readErr
		}
		manifests[step] = member
		manifestBytes[step] = raw
		inputs[key] = member
	}
	info, err := build.ReadProofRecordedRun(ctx, filepath.Join(work, rel), rel, env.buildOptions(ctx), manifestBytes)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if err = checkRecordedGolden(info); err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	dumpMember, err := BindFile(ctx, work, dumpKey)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if dumpMember.Size != info.DumpSize || dumpMember.SHA256 != info.DumpSHA256 {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, errors.New("recorded dump mismatch"))
	}
	buildMember, err := BindFile(ctx, work, buildKey)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if buildMember.SHA256 != info.BuildSHA256 {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, errors.New("recorded build mismatch"))
	}
	reportMember, err := BindFile(ctx, work, reportKey)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if reportMember.SHA256 != info.ReportSHA256 {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, errors.New("recorded report mismatch"))
	}
	identityMember, err := BindFile(ctx, work, identityKey)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if identityMember.SHA256 != info.IdentitySHA256 {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, errors.New("recorded identity mismatch"))
	}
	goldenMember, err := BindFile(ctx, work, goldenKey)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	if goldenMember.SHA256 != info.GoldenSHA256 {
		return FrozenRecordedRun{}, nil, nil, fail(CodeBinding, errors.New("recorded golden mismatch"))
	}
	versions, err := readIdentityVersions(info.IdentityBytes, rel)
	if err != nil {
		return FrozenRecordedRun{}, nil, nil, err
	}
	evidence[rel] = FrozenEvidence{Cases: info.Cases, Report: &info.Report, ReportRaw: info.ReportRaw, Golden: info.Golden, Controls: info.Controls, RetrievalRecipe: info.RetrievalRecipe, LexicalRuntime: info.LexicalRuntime}
	inputs[dumpKey] = dumpMember
	inputs[buildKey] = buildMember
	inputs[reportKey] = reportMember
	inputs[identityKey] = identityMember
	inputs[goldenKey] = goldenMember
	return FrozenRecordedRun{
		Rel:            rel,
		Dump:           dumpMember,
		Build:          buildMember,
		Report:         reportMember,
		Identity:       identityMember,
		Golden:         goldenMember,
		LexicalRuntime: info.LexicalRuntime,
		Manifests:      manifests,
	}, info.Dense, versions, nil
}

func checkRecordedGolden(info build.ProofRecordedInfo) error {
	if len(info.Golden) == 0 {
		return fail(CodeFreeze, errors.New("recorded run holds no case file"))
	}
	return nil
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
