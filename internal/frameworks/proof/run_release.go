//go:build frameworksproof

package proof

import (
	"errors"

	"danny.vn/trachuan/internal/frameworks/build"
)

const (
	builtDump     = "build/frameworks.dump"
	builtIdentity = "evaluate/identity.jsonl"
)

func ReplayReleases(f *Frozen, pairs []BuiltPair) ([]ReplayRelease, error) {
	if f == nil || len(pairs) != len(f.Pools) {
		return nil, fail(CodeInternal, errors.New("built pairs do not match the frozen pools"))
	}
	versions := make(map[string][]VersionKey, len(f.Pools))
	for _, pool := range f.Pools {
		versions[pool.Name] = poolVersionKeys(pool)
	}
	active := f.Baseline.Active
	signed, err := f.originalRelease(RoleSigned, "base", active.Rel, active.Dump, active.Identity)
	if err != nil {
		return nil, err
	}
	releases := []ReplayRelease{signed}
	for _, name := range []string{"two", "eight"} {
		run, ok := f.Baseline.Recorded[name]
		if !ok {
			continue
		}
		recorded, recordedErr := f.originalRelease(RoleRecorded, name, run.Rel, run.Dump, run.Identity)
		if recordedErr != nil {
			return nil, recordedErr
		}
		releases = append(releases, recorded)
	}
	for i, pool := range f.Pools {
		for _, side := range []struct {
			built BuiltRelease
			role  ReleaseRole
			rel   string
		}{
			{pairs[i].Baseline, RoleBaseline, pool.Baseline.Rel},
			{pairs[i].Trial, RoleTrial, pool.Trial.Rel},
		} {
			if side.built.Role != side.role || side.built.Pool != pool.Name || side.built.Run.Release != side.rel {
				return nil, fail(CodeInternal, errors.New("built release is not the frozen one"))
			}
			release, builtErr := builtRelease(side.built)
			if builtErr != nil {
				return nil, builtErr
			}
			releases = append(releases, release)
		}
	}
	for i := range releases {
		releases[i].Versions = versions[releases[i].Pool]
	}
	return releases, nil
}

func (f *Frozen) originalRelease(role ReleaseRole, pool, rel string, dump, identity Member) (ReplayRelease, error) {
	evidence := f.Evidence[rel]
	if evidence.Report == nil || len(evidence.RetrievalRecipe) == 0 {
		return ReplayRelease{}, fail(CodeInternal, errors.New("frozen evidence of an original release unavailable"))
	}
	return ReplayRelease{
		Role: role, Pool: pool, Dump: dump,
		Binding:        ReleaseBinding{Rel: rel, Recipe: 2, RecipeHashes: evidence.Report.RecipeHashes, RetrievalRecipe: evidence.RetrievalRecipe, Identity: identity},
		LexicalRuntime: evidence.LexicalRuntime, Cases: evidence.Cases, Controls: evidence.Controls, Report: *evidence.Report,
	}, nil
}

func builtRelease(built BuiltRelease) (ReplayRelease, error) {
	run := built.Run
	dump, dumpOK := run.Artifacts[builtDump]
	identity, identityOK := run.Artifacts[builtIdentity]
	if !dumpOK || !identityOK {
		return ReplayRelease{}, fail(CodeInternal, errors.New("built release artifacts unavailable"))
	}
	recipe := 2
	if built.Role == RoleTrial {
		recipe = 4
	}
	return ReplayRelease{
		Role: built.Role, Pool: built.Pool, Dump: artifactMember(dump),
		Binding:        ReleaseBinding{Rel: run.Release, Recipe: recipe, RecipeHashes: run.Report.RecipeHashes, RetrievalRecipe: run.RetrievalRecipe, Identity: artifactMember(identity)},
		LexicalRuntime: run.LexicalRuntime, Cases: run.Cases, Controls: run.Controls, Report: run.Report,
	}, nil
}

func artifactMember(artifact build.ProofArtifact) Member {
	return Member{Size: artifact.Size, SHA256: artifact.SHA256}
}

func poolVersionKeys(pool FrozenPool) []VersionKey {
	keys := make([]VersionKey, 0, len(pool.Versions))
	for _, version := range pool.Versions {
		keys = append(keys, VersionKey{Code: version[0], Version: version[1]})
	}
	return keys
}
