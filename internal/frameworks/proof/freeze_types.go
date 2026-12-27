//go:build frameworksproof

package proof

import (
	"encoding/json"
	"slices"

	"danny.vn/trachuan/internal/frameworks/build"
)

var (
	freezeFields = []string{"baseline", "fixtures", "holdout", "pools", "recipes", "rules", "runtime"}
	errNoFreeze  = codedSentinel{message: "freeze unavailable", code: CodeInternal}
)

type VerifyOptions struct {
	SnapshotOnly bool
}

type Frozen struct {
	ID             string                       `json:"-"`
	ManifestMember Member                       `json:"-"`
	Raw            []byte                       `json:"-"`
	Inputs         map[string]Member            `json:"-"`
	Evidence       map[string]FrozenEvidence    `json:"-"`
	Pools          []FrozenPool                 `json:"pools"`
	Baseline       FrozenBaseline               `json:"baseline"`
	Recipes        map[string]FrozenPoolRecipes `json:"recipes"`
	Runtime        FrozenRuntime                `json:"runtime"`
	Fixtures       FrozenFixtures               `json:"fixtures"`
	Holdout        FrozenHoldout                `json:"holdout"`
	Rules          Rules                        `json:"rules"`
}

type FrozenEvidence struct {
	Cases     []build.GoldenCase
	Report    *build.EvaluationReport
	ReportRaw []byte
	Golden    []byte

	Controls        []build.Control
	RetrievalRecipe json.RawMessage
	LexicalRuntime  map[string]string
}

type FrozenPool struct {
	Name     string            `json:"name"`
	Baseline FrozenPoolRelease `json:"baseline"`
	Trial    FrozenPoolRelease `json:"trial"`
	Versions [][2]string       `json:"versions"`
}

type FrozenPoolRelease struct {
	Rel            string `json:"rel"`
	Mode           string `json:"mode"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
}

type FrozenBaseline struct {
	Selection Member                       `json:"selection"`
	Active    FrozenActiveBaseline         `json:"active"`
	Recorded  map[string]FrozenRecordedRun `json:"recorded"`
	Floors    FrozenFloors                 `json:"floors"`
	Pools     map[string]FrozenPoolInputs  `json:"pools"`
}

type FrozenActiveBaseline struct {
	Rel            string `json:"rel"`
	Sequence       int64  `json:"sequence"`
	ManifestSHA256 string `json:"manifest_sha256"`
	PairManifest   Member `json:"pair_manifest"`
	PairBundle     Member `json:"pair_bundle"`
	Report         Member `json:"report"`
	Identity       Member `json:"identity"`
	Dump           Member `json:"dump"`
	Build          Member `json:"build"`
	Golden         Member `json:"golden"`
}

type FrozenRecordedRun struct {
	Rel            string            `json:"rel"`
	Dump           Member            `json:"dump"`
	Build          Member            `json:"build"`
	Report         Member            `json:"report"`
	Identity       Member            `json:"identity"`
	Golden         Member            `json:"golden"`
	LexicalRuntime map[string]string `json:"lexical_runtime"`
	Manifests      map[string]Member `json:"manifests"`
}

type FrozenFloors struct {
	Public   Member `json:"public"`
	Licensed Member `json:"licensed"`
}

type FrozenPoolInputs struct {
	Golden            Member                  `json:"golden"`
	Review            Member                  `json:"review"`
	MappedCasesSHA256 string                  `json:"mapped_cases_sha256"`
	CaseCounts        []build.GoldenCaseCount `json:"case_counts"`
	MappingEdges      *Member                 `json:"mapping_edges"`
	Titles            *Member                 `json:"titles"`
	LawReleases       json.RawMessage         `json:"law_releases"`
	LawInputs         map[string]Member       `json:"law_inputs"`
}

type FrozenPoolRecipes struct {
	Baseline FrozenModeRecipes `json:"baseline"`
	Trial    FrozenModeRecipes `json:"trial"`
}

type FrozenModeRecipes struct {
	Steps             map[string]json.RawMessage   `json:"steps"`
	RetrievalDraft    json.RawMessage              `json:"retrieval_draft"`
	CalibrationPolicy build.ProofCalibrationPolicy `json:"calibration_policy"`
}

type FrozenRuntime struct {
	Executable  Member                     `json:"executable"`
	Current     json.RawMessage            `json:"current"`
	Predecessor json.RawMessage            `json:"predecessor"`
	Recorded    map[string]json.RawMessage `json:"recorded"`
}

type FrozenFixtures struct {
	Embedded map[string]Member `json:"embedded"`
	Free     FrozenFileBinding `json:"free"`
}

type FrozenFileBinding struct {
	Input string `json:"input"`
	Member
}

type FrozenHoldout struct {
	Input string `json:"input"`
	Member
}

func (f *Frozen) ReferencedReleases() []string {
	rels := make([]string, 0, len(f.Pools)*2+3)
	for _, p := range f.Pools {
		rels = append(rels, p.Baseline.Rel, p.Trial.Rel)
	}
	rels = append(rels, f.Baseline.Active.Rel)
	for _, name := range []string{"two", "eight"} {
		if rec, ok := f.Baseline.Recorded[name]; ok {
			rels = append(rels, rec.Rel)
		}
	}
	slices.Sort(rels)
	return slices.Compact(rels)
}

func (f *Frozen) Roots() Roots {
	return Roots{ID: f.ID, Releases: f.ReferencedReleases(), Active: f.Baseline.Active.Rel}
}

func (f *Frozen) PoolSpecs() []Pool {
	out := make([]Pool, 0, len(f.Pools))
	for _, p := range f.Pools {
		out = append(out, Pool{Name: p.Name, Baseline: p.Baseline.Rel, Trial: p.Trial.Rel})
	}
	return out
}
