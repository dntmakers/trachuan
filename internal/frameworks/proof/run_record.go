//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
)

const (
	builtManifest     = "build/build.json"
	builtCalibrations = "build/calibration.json"
	builtReport       = "evaluate/report.json"
	builtSidecar      = "evaluate/paired-abstention.json"
)

var (
	runFields = []string{"gates", "pairs"}
	runSteps  = []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"}
)

type RunReleasePin struct {
	Release          string            `json:"release"`
	Manifests        map[string]Member `json:"manifests"`
	Dump             Member            `json:"dump"`
	Build            Member            `json:"build"`
	RetrievalRecipe  json.RawMessage   `json:"retrieval_recipe"`
	Calibrations     Member            `json:"calibrations"`
	Report           Member            `json:"report"`
	Identity         Member            `json:"identity"`
	PairedAbstention *Member           `json:"paired_abstention"`
}

type RunPairPin struct {
	Pool     string        `json:"pool"`
	Baseline RunReleasePin `json:"baseline"`
	Trial    RunReleasePin `json:"trial"`
}

type AssembledRun struct {
	Record Record
	Files  map[string][]byte
	Run    RecordedRun
}

func AssembleRun(f *Frozen, evidence RunEvidence) (AssembledRun, error) {
	if f == nil {
		return AssembledRun{}, errNoFreeze
	}
	files, err := encodeRunFiles(evidence)
	if err != nil {
		return AssembledRun{}, err
	}
	record, err := newRunRecord(f, evidence.Pairs, evidence.Gates, files)
	if err != nil {
		return AssembledRun{}, err
	}
	raw, err := EncodeRecord(record)
	if err != nil {
		return AssembledRun{}, err
	}
	run, err := DecodeRunRecord(raw, f, evidence.Pairs, files)
	if err != nil {
		return AssembledRun{}, err
	}
	return AssembledRun{Record: record, Files: files, Run: run}, nil
}

func DecodeRunRecord(raw []byte, f *Frozen, pairs []BuiltPair, files map[string][]byte) (RecordedRun, error) {
	if f == nil {
		return RecordedRun{}, errNoFreeze
	}
	record, err := DecodeRecord(raw, f.ID, "run", runFields, func(map[string]json.RawMessage) (Roots, error) { return f.Roots(), nil })
	if err != nil {
		return RecordedRun{}, err
	}
	if err = checkRunPairs(f, pairs); err != nil {
		return RecordedRun{}, err
	}
	if !slices.Equal(slices.Sorted(maps.Keys(files)), runFiles) || !maps.Equal(record.Outputs, runOutputs(f.ID, files)) {
		return RecordedRun{}, fail(CodeInputChanged, errors.New("run members differ from the manifest"))
	}
	evidence, replays, err := decodeRunFiles(f, pairs, files)
	if err != nil {
		return RecordedRun{}, err
	}
	parity, err := recordedParity(record.Fields["gates"])
	if err != nil {
		return RecordedRun{}, err
	}
	if evidence.Gates, err = runGates(f, replays, evidence, parity); err != nil {
		return RecordedRun{}, err
	}
	if !exactjson.MatchesJSON(record.Fields["gates"], evidence.Gates) {
		return RecordedRun{}, errGateEvidence
	}
	expected, err := newRunRecord(f, pairs, evidence.Gates, files)
	if err != nil {
		return RecordedRun{}, err
	}
	encoded, err := EncodeRecord(expected)
	if err != nil {
		return RecordedRun{}, err
	}
	if !bytes.Equal(encoded, raw) {
		return RecordedRun{}, fail(CodeInputChanged, errors.New("run manifest differs from the sealed releases"))
	}
	return recordedRun(evidence), nil
}

func checkRunPairs(f *Frozen, pairs []BuiltPair) error {
	if len(pairs) != len(f.Pools) {
		return fail(CodeInternal, errors.New("built pairs do not match the frozen pools"))
	}
	for i, pool := range f.Pools {
		inputs, recipes := f.Baseline.Pools[pool.Name], f.Recipes[pool.Name]
		difference := frozenDifference(pairs[i].Baseline.Run, f.Baseline.Active, inputs, RoleBaseline, pool.Baseline, recipes.Baseline)
		if difference == "" {
			difference = frozenDifference(pairs[i].Trial.Run, f.Baseline.Active, inputs, RoleTrial, pool.Trial, recipes.Trial)
		}
		if difference != "" {
			return fail(CodeInputChanged, errors.New("sealed release differs from the freeze: "+difference))
		}
	}
	return nil
}

func newRunRecord(f *Frozen, pairs []BuiltPair, gates []GateResult, files map[string][]byte) (Record, error) {
	inputs := map[string]Member{stagePrefix(f.ID, "freeze") + "manifest.json": f.ManifestMember}
	pins := make([]RunPairPin, 0, len(pairs))
	for _, pair := range pairs {
		pin := RunPairPin{Pool: pair.Pool}
		for _, side := range []struct {
			built BuiltRelease
			pin   *RunReleasePin
		}{{pair.Baseline, &pin.Baseline}, {pair.Trial, &pin.Trial}} {
			var err error
			if *side.pin, err = releasePin(side.built); err != nil {
				return Record{}, err
			}
			side.pin.addInputs(inputs)
		}
		pins = append(pins, pin)
	}
	record := Record{ID: f.ID, Stage: "run", Inputs: inputs, Outputs: runOutputs(f.ID, files), Fields: map[string]json.RawMessage{}}
	for name, value := range map[string]any{"gates": gates, "pairs": pins} {
		raw, err := json.Marshal(value)
		if err != nil {
			return Record{}, fail(CodeInternal, err)
		}
		record.Fields[name] = raw
	}
	return record, nil
}

func runOutputs(id string, files map[string][]byte) map[string]Member {
	outputs := make(map[string]Member, len(files))
	for name, raw := range files {
		outputs[stagePrefix(id, "run")+name] = memberOf(raw)
	}
	return outputs
}

func releasePin(built BuiltRelease) (RunReleasePin, error) {
	unavailable := fail(CodeInternal, errors.New("built release artifacts unavailable"))
	run := built.Run
	pin := RunReleasePin{Release: run.Release, Manifests: map[string]Member{}, RetrievalRecipe: run.RetrievalRecipe}
	for _, step := range runSteps {
		raw, ok := run.Manifests[step]
		if !ok {
			return RunReleasePin{}, unavailable
		}
		pin.Manifests[step] = memberOf(raw)
	}
	for name, member := range map[string]*Member{
		builtDump: &pin.Dump, builtManifest: &pin.Build, builtCalibrations: &pin.Calibrations, builtReport: &pin.Report, builtIdentity: &pin.Identity,
	} {
		artifact, ok := run.Artifacts[name]
		if !ok {
			return RunReleasePin{}, unavailable
		}
		*member = artifactMember(artifact)
	}
	sidecar, present := run.Artifacts[builtSidecar]
	if len(run.Manifests) != len(runSteps) || len(run.RetrievalRecipe) == 0 || present != (built.Role == RoleTrial) ||
		pin.Report != memberOf(run.ReportRaw) || present && artifactMember(sidecar) != memberOf(run.Sidecar) {
		return RunReleasePin{}, unavailable
	}
	if present {
		member := artifactMember(sidecar)
		pin.PairedAbstention = &member
	}
	return pin, nil
}

func (p RunReleasePin) addInputs(inputs map[string]Member) {
	for step, member := range p.Manifests {
		inputs[p.Release+"/"+step+"/manifest.json"] = member
	}
	for name, member := range map[string]Member{builtDump: p.Dump, builtManifest: p.Build, builtCalibrations: p.Calibrations, builtReport: p.Report, builtIdentity: p.Identity} {
		inputs[p.Release+"/"+name] = member
	}
	if p.PairedAbstention != nil {
		inputs[p.Release+"/"+builtSidecar] = *p.PairedAbstention
	}
}
