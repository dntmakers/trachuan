//go:build frameworksproof

package proof

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/releaseverify"
)

const previousGolden = "previous/golden.csv"

var errMissingPreviousGolden = codedSentinel{message: "trial snapshot lacks the signed golden CSV", code: CodeFreeze}

type poolDraft struct {
	name      string
	baseline  FrozenPoolRelease
	trial     FrozenPoolRelease
	versions  [][2]string
	recipes   FrozenPoolRecipes
	inputs    FrozenPoolInputs
	floors    FrozenFloors
	goldenSHA string
}

func validatePoolSelection(pools []Pool, sel stagedBaseline) ([]string, error) {
	if len(pools) < 3 {
		return nil, fail(CodeFreeze, errors.New("missing required pools"))
	}
	seenNames := map[string]bool{}
	seenRels := map[string]bool{
		sel.Active.Rel:        true,
		sel.Recorded["two"]:   true,
		sel.Recorded["eight"]: true,
	}
	allRels := []string{sel.Active.Rel, sel.Recorded["two"], sel.Recorded["eight"]}
	for _, p := range pools {
		if !validPoolName(p.Name) || seenNames[p.Name] {
			return nil, fail(CodeFreeze, errors.New("invalid or duplicate pool name"))
		}
		seenNames[p.Name] = true
		for _, rel := range []string{p.Baseline, p.Trial} {
			if !releaseverify.ValidFrameworksRelease(rel) || seenRels[rel] {
				return nil, fail(CodeFreeze, errors.New("invalid or reused release id"))
			}
			seenRels[rel] = true
			allRels = append(allRels, rel)
		}
	}
	for _, required := range []string{"base", "two", "eight"} {
		if !seenNames[required] {
			return nil, fail(CodeFreeze, errors.New("missing required pool"))
		}
	}
	slices.Sort(allRels)
	return allRels, nil
}

func bindPool(ctx context.Context, work string, env Env, p Pool, active FrozenActiveBaseline, snapshotOnly bool, inputs map[string]Member, evidence map[string]FrozenEvidence) (poolDraft, error) {
	baseView, baseMembers, err := bindPoolRelease(ctx, work, env, p.Baseline, build.ProofBaselineMode, active, snapshotOnly, inputs)
	if err != nil {
		return poolDraft{}, err
	}
	trialView, _, err := bindPoolRelease(ctx, work, env, p.Trial, build.ProofTrialMode, active, snapshotOnly, inputs)
	if err != nil {
		return poolDraft{}, err
	}
	if !baseView.SameExceptMode(trialView) || baseView.MappedCasesSHA256 != trialView.MappedCasesSHA256 {
		return poolDraft{}, fail(CodeFreeze, errors.New("pool snapshots differ beyond run mode"))
	}
	if _, frozen := trialView.Outputs[previousGolden]; !frozen && trialView.Outputs["trachuan/golden.csv"] != active.Golden.SHA256 {
		return poolDraft{}, errMissingPreviousGolden
	}
	evidence[p.Baseline] = FrozenEvidence{Cases: baseView.Cases}
	evidence[p.Trial] = FrozenEvidence{Cases: trialView.Cases}
	lawInputs := map[string]Member{}
	for name, member := range baseMembers {
		if strings.HasPrefix(name, "law/") || (strings.HasPrefix(name, "sources/") && strings.HasSuffix(name, "-knowledge.yaml")) {
			lawInputs[name] = member
		}
	}
	var mappingEdges, titles *Member
	if m, ok := baseMembers["trachuan/mapping-edges.jsonl"]; ok {
		copied := m
		mappingEdges = &copied
	}
	if m, ok := baseMembers["trachuan/titles.csv"]; ok {
		copied := m
		titles = &copied
	}
	return poolDraft{
		name:     p.Name,
		baseline: FrozenPoolRelease{Rel: p.Baseline, Mode: baseView.Mode, SnapshotSHA256: baseView.ManifestSHA256},
		trial:    FrozenPoolRelease{Rel: p.Trial, Mode: trialView.Mode, SnapshotSHA256: trialView.ManifestSHA256},
		versions: baseView.Versions,
		recipes: FrozenPoolRecipes{
			Baseline: FrozenModeRecipes{Steps: baseView.Recipes, RetrievalDraft: baseView.RetrievalDraft, CalibrationPolicy: baseView.CalibrationPolicy},
			Trial:    FrozenModeRecipes{Steps: trialView.Recipes, RetrievalDraft: trialView.RetrievalDraft, CalibrationPolicy: trialView.CalibrationPolicy},
		},
		inputs: FrozenPoolInputs{
			Golden:            baseMembers["trachuan/golden.csv"],
			Review:            baseMembers["trachuan/golden-review.yaml"],
			MappedCasesSHA256: baseView.MappedCasesSHA256,
			CaseCounts:        baseView.CaseCounts,
			MappingEdges:      mappingEdges,
			Titles:            titles,
			LawReleases:       baseView.LawReleases,
			LawInputs:         lawInputs,
		},
		floors: FrozenFloors{
			Public:   baseMembers["sources/frameworks-floors.yaml"],
			Licensed: baseMembers["trachuan/floors.yaml"],
		},
		goldenSHA: baseMembers["trachuan/golden.csv"].SHA256,
	}, nil
}

func bindPoolRelease(ctx context.Context, work string, env Env, rel, expectedMode string, active FrozenActiveBaseline, snapshotOnly bool, inputs map[string]Member) (build.ProofRelease, map[string]Member, error) {
	markerKey := rel + "/.run-mode"
	markerBytes, markerMember, err := ReadBounded(work, markerKey, 64)
	if errors.Is(err, errTooLarge) {
		return build.ProofRelease{}, nil, fail(CodeFreeze, err)
	}
	if err != nil {
		return build.ProofRelease{}, nil, err
	}
	manifestKey := rel + "/snapshot/manifest.json"
	manifestBytes, manifestMember, err := ReadBounded(work, manifestKey, maxManifestBytes)
	if errors.Is(err, errTooLarge) {
		return build.ProofRelease{}, nil, fail(CodeFreeze, err)
	}
	if err != nil {
		return build.ProofRelease{}, nil, err
	}
	view, err := build.ReadProofRelease(ctx, filepath.Join(work, rel), env.buildOptions(ctx), markerBytes, manifestBytes, snapshotOnly)
	if err != nil {
		return build.ProofRelease{}, nil, err
	}
	if view.Mode != expectedMode {
		return build.ProofRelease{}, nil, fail(CodeFreeze, errors.New("unexpected release run mode"))
	}
	for name, want := range map[string]string{
		"previous/manifest.json":           active.PairManifest.SHA256,
		"previous/manifest.sigstore.json":  active.PairBundle.SHA256,
		"trachuan/previous-report.json":    active.Report.SHA256,
		"trachuan/previous-identity.jsonl": active.Identity.SHA256,
	} {
		if view.Outputs[name] != want {
			return build.ProofRelease{}, nil, fail(CodeBinding, errors.New("snapshot predecessor mismatch"))
		}
	}
	inputs[markerKey] = markerMember
	inputs[manifestKey] = manifestMember
	members := make(map[string]Member, len(view.Outputs))
	for name, expectedSHA := range view.Outputs {
		key := rel + "/snapshot/" + name
		member, bindErr := BindFile(ctx, work, key)
		if bindErr != nil {
			return build.ProofRelease{}, nil, bindErr
		}
		if member.SHA256 != expectedSHA {
			return build.ProofRelease{}, nil, fail(CodeInputChanged, errors.New("snapshot member changed"))
		}
		inputs[key] = member
		members[name] = member
	}
	return view, members, nil
}

func orderPoolChain(drafts []poolDraft, activeVersions [][2]string, recordedVersions map[string][][2]string) ([]poolDraft, error) {
	for i := 0; i < len(drafts); i++ {
		for j := i + 1; j < len(drafts); j++ {
			a, b := drafts[i].versions, drafts[j].versions
			if equalVersions(a, b) || (!strictSubset(a, b) && !strictSubset(b, a)) {
				return nil, fail(CodeFreeze, errors.New("pools do not form a strict inclusion chain"))
			}
		}
	}
	ordered := slices.Clone(drafts)
	slices.SortFunc(ordered, func(a, b poolDraft) int {
		if strictSubset(a.versions, b.versions) {
			return -1
		}
		if strictSubset(b.versions, a.versions) {
			return 1
		}
		return 0
	})
	if len(ordered) < 3 || ordered[0].name != "base" || ordered[1].name != "two" || ordered[2].name != "eight" {
		return nil, fail(CodeFreeze, errors.New("invalid required pool chain"))
	}
	for i := 0; i < len(ordered)-1; i++ {
		if !strictSubset(ordered[i].versions, ordered[i+1].versions) {
			return nil, fail(CodeFreeze, errors.New("pools do not form a strict inclusion chain"))
		}
	}
	baseCount := len(ordered[0].versions)
	if !equalVersions(ordered[0].versions, activeVersions) ||
		!equalVersions(ordered[1].versions, recordedVersions["two"]) || len(ordered[1].versions)-baseCount != 2 ||
		!equalVersions(ordered[2].versions, recordedVersions["eight"]) || len(ordered[2].versions)-baseCount != 8 {
		return nil, fail(CodeFreeze, errors.New("pool membership mismatch"))
	}
	return ordered, nil
}
