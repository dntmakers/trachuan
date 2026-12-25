//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

type storedRun struct {
	*runFixture
	record Record
	files  map[string][]byte
}

func newStoredRun(t *testing.T) *storedRun {
	t.Helper()
	r := newRunFixture(t)
	record, files, err := AssembleRun(r.frozen, r.evidence(t))
	require.NoError(t, err)
	return &storedRun{runFixture: r, record: record, files: files}
}

func (s *storedRun) decode(t *testing.T) (RunEvidence, error) {
	t.Helper()
	raw, err := EncodeRecord(s.record)
	require.NoError(t, err)
	return DecodeRunRecord(raw, s.frozen, s.pairs, s.files)
}

func (s *storedRun) replace(name string, raw []byte) {
	s.files[name] = raw
	s.record.Outputs["proof/"+testID+"/run/"+name] = memberOf(raw)
}

func (s *storedRun) lines(name string, edit func([][]byte) [][]byte) {
	lines := bytes.SplitAfter(bytes.TrimSuffix(s.files[name], []byte("\n")), []byte("\n"))
	lines[len(lines)-1] = append(slices.Clone(lines[len(lines)-1]), '\n')
	s.replace(name, bytes.Join(edit(lines), nil))
}

func (s *storedRun) field(t *testing.T, name string, value any) {
	t.Helper()
	s.record.Fields[name] = matrixJSON(t, value)
}

func (s *storedRun) gates(t *testing.T) []GateResult {
	t.Helper()
	var gates []GateResult
	require.NoError(t, json.Unmarshal(s.record.Fields["gates"], &gates))
	return gates
}

func TestAssembleRun_BindsTheEvidence(t *testing.T) {
	r := newRunFixture(t)
	evidence := r.evidence(t)
	record, files, err := AssembleRun(r.frozen, evidence)
	require.NoError(t, err)
	require.Equal(t, []string{"comparisons.jsonl", "outcomes.jsonl", "pools.jsonl", "retention.jsonl", "vectors.jsonl"}, slices.Sorted(maps.Keys(files)))
	require.Equal(t, "run", record.Stage)
	require.Len(t, record.Outputs, 5)
	for name, raw := range files {
		require.Equal(t, memberOf(raw), record.Outputs["proof/"+testID+"/run/"+name])
	}
	require.Len(t, record.Inputs, 1+4*12+2)
	require.Equal(t, r.frozen.ManifestMember, record.Inputs["proof/"+testID+"/freeze/manifest.json"])
	require.Equal(t, memberOf([]byte("dump 20990112")), record.Inputs["20990112/build/frameworks.dump"])
	require.Equal(t, memberOf([]byte("relate 20990111")), record.Inputs["20990111/relate/manifest.json"])
	require.Equal(t, memberOf(r.pairs[1].Trial.Run.Sidecar), record.Inputs["20990114/evaluate/paired-abstention.json"])
	require.NotContains(t, record.Inputs, "20990113/evaluate/paired-abstention.json")

	raw, err := EncodeRecord(record)
	require.NoError(t, err)
	decoded, err := DecodeRunRecord(raw, r.frozen, r.pairs, files)
	require.NoError(t, err)
	require.Equal(t, evidence, decoded)
	for _, private := range []string{"private-", "invented"} {
		require.NotContains(t, string(raw), private)
		for name, member := range files {
			require.NotContains(t, string(member), private, name)
		}
	}
}

func TestAssembleRun_RecordsAFailedGate(t *testing.T) {
	r := newRunFixture(t)
	r.parity["base"] = GateResult{Gate: "free_only_parity", Key: "base", Reason: CodeFreeOnlyParity}
	r.scores["20990101"] = instead("private-free-b", "open", emptyResponse, nil)
	r.engines["20990114"] = instead("private-free-a", "filtered", emptyResponse, nil)
	evidence := r.evidence(t)
	require.Len(t, failedGates(evidence), 4)
	record, files, err := AssembleRun(r.frozen, evidence)
	require.NoError(t, err)
	decoded, err := (&storedRun{runFixture: r, record: record, files: files}).decode(t)
	require.NoError(t, err)
	require.Equal(t, evidence, decoded)
}

func TestAssembleRun_RefusesEvidenceThatDoesNotReadBack(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*RunEvidence)
		code   string
	}{
		"dropped pool":       {func(e *RunEvidence) { e.Pools = e.Pools[1:] }, CodeEvidence},
		"dropped outcome":    {func(e *RunEvidence) { e.Outcomes = e.Outcomes[1:] }, CodeEvidence},
		"dropped comparison": {func(e *RunEvidence) { e.Comparisons = e.Comparisons[1:] }, CodeEvidence},
		"dropped retention":  {func(e *RunEvidence) { e.Retention = e.Retention[1:] }, CodeEvidence},
		"dropped gate":       {func(e *RunEvidence) { e.Gates = e.Gates[1:] }, CodeEvidence},
		"no gate":            {func(e *RunEvidence) { e.Gates = nil }, CodeEvidence},
		"dropped manifest":   {func(e *RunEvidence) { delete(e.Pairs[0].Baseline.Run.Manifests, "relate") }, CodeInternal},
		"extra manifest":     {func(e *RunEvidence) { e.Pairs[0].Baseline.Run.Manifests["other"] = []byte("x") }, CodeInternal},
		"dropped sidecar":    {func(e *RunEvidence) { delete(e.Pairs[0].Trial.Run.Artifacts, builtSidecar) }, CodeInternal},
		"another sidecar":    {func(e *RunEvidence) { e.Pairs[0].Trial.Run.Sidecar = []byte("{}") }, CodeInternal},
		"baseline sidecar": {func(e *RunEvidence) {
			e.Pairs[0].Baseline.Run.Artifacts[builtSidecar] = e.Pairs[0].Trial.Run.Artifacts[builtSidecar]
		}, CodeInternal},
		"another report":      {func(e *RunEvidence) { e.Pairs[0].Trial.Run.ReportRaw = []byte("{}") }, CodeInternal},
		"no retrieval recipe": {func(e *RunEvidence) { e.Pairs[0].Trial.Run.RetrievalRecipe = nil }, CodeInternal},
		"dropped calibration": {func(e *RunEvidence) { delete(e.Pairs[1].Trial.Run.Artifacts, builtCalibrations) }, CodeInternal},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRunFixture(t)
			evidence := r.evidence(t)
			tc.change(&evidence)
			record, files, err := AssembleRun(r.frozen, evidence)
			require.Equal(t, tc.code, Code(err))
			require.Zero(t, record)
			require.Nil(t, files)
		})
	}
}

func TestDecodeRunRecord_RefusesAnotherRun(t *testing.T) {
	first := func(lines [][]byte) [][]byte { return lines[1:] }
	reversed := func(lines [][]byte) [][]byte { slices.Reverse(lines); return lines }
	cases := map[string]struct {
		change func(*testing.T, *storedRun)
		code   string
	}{
		"unchanged":       {func(*testing.T, *storedRun) {}, ""},
		"unpinned change": {func(_ *testing.T, s *storedRun) { s.files["pools.jsonl"] = append(s.files["pools.jsonl"], '\n') }, CodeInputChanged},
		"missing file":    {func(_ *testing.T, s *storedRun) { delete(s.files, "vectors.jsonl") }, CodeInputChanged},
		"file never written": {func(_ *testing.T, s *storedRun) {
			delete(s.files, "vectors.jsonl")
			delete(s.record.Outputs, "proof/"+testID+"/run/vectors.jsonl")
		}, CodeInputChanged},
		"another file": {func(_ *testing.T, s *storedRun) { s.replace("other.jsonl", []byte("{}\n")) }, CodeInputChanged},
		"vector of another release": {func(_ *testing.T, s *storedRun) {
			s.replace("vectors.jsonl", bytes.Replace(s.files["vectors.jsonl"], []byte("20990114"), []byte("20990115"), 1))
		}, CodeEvidence},
		"another vector": {func(t *testing.T, s *storedRun) {
			s.lines("vectors.jsonl", func(lines [][]byte) [][]byte {
				var row VectorRow
				require.NoError(t, json.Unmarshal(lines[0], &row))
				lines[0] = bytes.Replace(lines[0], []byte(row.VectorSHA256), []byte(hexDigest("other")), 1)
				return lines
			})
		}, CodeVector},
		"another freeze": {func(_ *testing.T, s *storedRun) { s.frozen.ManifestMember.SHA256 = hexDigest("other") }, CodeInputChanged},
		"another dump": {func(_ *testing.T, s *storedRun) {
			s.record.Inputs["20990112/build/frameworks.dump"] = memberOf([]byte("other"))
		}, CodeInputChanged},
		"dropped input":      {func(_ *testing.T, s *storedRun) { delete(s.record.Inputs, "20990112/relate/manifest.json") }, CodeInputChanged},
		"another stage":      {func(_ *testing.T, s *storedRun) { s.record.Stage = "check" }, CodeInputChanged},
		"another identifier": {func(_ *testing.T, s *storedRun) { s.frozen.ID = "f" + testID[1:] }, CodeInputChanged},
		"extra field":        {func(t *testing.T, s *storedRun) { s.field(t, "note", 1) }, CodeInputChanged},
		"missing field":      {func(_ *testing.T, s *storedRun) { delete(s.record.Fields, "pairs") }, CodeInputChanged},
		"another pair pin":   {func(t *testing.T, s *storedRun) { s.field(t, "pairs", []RunPairPin{}) }, CodeInputChanged},
		"another sealed release": {func(_ *testing.T, s *storedRun) {
			s.pairs[1].Trial.Run.Manifests["embed"] = []byte("other")
		}, CodeInputChanged},
		"release outside the freeze": {func(_ *testing.T, s *storedRun) {
			s.frozen.Pools[1].Trial.SnapshotSHA256 = hexDigest("other")
		}, CodeInputChanged},
		"baseline outside the freeze": {func(_ *testing.T, s *storedRun) {
			s.frozen.Pools[0].Baseline.Mode = "other"
		}, CodeInputChanged},
		"missing pair": {func(_ *testing.T, s *storedRun) { s.pairs = s.pairs[:1] }, CodeInternal},
		"flipped parity": {func(t *testing.T, s *storedRun) {
			gates := s.gates(t)
			i := slices.IndexFunc(gates, func(g GateResult) bool { return g.Gate == parityGate })
			gates[i].Pass = false
			s.field(t, "gates", gates)
		}, CodeEvidence},
		"dropped parity": {func(t *testing.T, s *storedRun) {
			s.field(t, "gates", slices.DeleteFunc(s.gates(t), func(g GateResult) bool { return g.Gate == parityGate && g.Key == "two" }))
		}, CodeEvidence},
		"repeated parity": {func(t *testing.T, s *storedRun) {
			gates := s.gates(t)
			i := slices.IndexFunc(gates, func(g GateResult) bool { return g.Gate == parityGate && g.Key == "two" })
			s.field(t, "gates", slices.Insert(gates, i, gates[i]))
		}, CodeEvidence},
		"unpinned row": {func(_ *testing.T, s *storedRun) {
			_, rest, _ := bytes.Cut(s.files["pools.jsonl"], []byte("\n"))
			s.files["pools.jsonl"] = rest
		}, CodeInputChanged},
		"pool binding": {func(t *testing.T, s *storedRun) {
			s.lines("pools.jsonl", func(lines [][]byte) [][]byte {
				lines[3] = append(editJSON(t, lines[3], putJSON("bindings.dump.size", 99)), '\n')
				return lines
			})
		}, CodeEvidence},
		"comparison change": {func(t *testing.T, s *storedRun) {
			s.lines("comparisons.jsonl", func(lines [][]byte) [][]byte {
				lines[0] = append(editJSON(t, lines[0], putJSON("changes.label", []any{"free-a"})), '\n')
				return lines
			})
		}, CodeEvidence},
		"gate shape": {func(_ *testing.T, s *storedRun) { s.record.Fields["gates"] = json.RawMessage(`[{"gate":"pools"}]`) }, CodeEvidence},
		"another gate order": {func(t *testing.T, s *storedRun) {
			gates := s.gates(t)
			slices.Reverse(gates)
			s.field(t, "gates", gates)
		}, CodeEvidence},
		"comparison text": {func(_ *testing.T, s *storedRun) {
			s.replace("comparisons.jsonl", bytes.Replace(s.files["comparisons.jsonl"], []byte(`"pass":true`), []byte(`"pass":false`), 1))
		}, CodeEvidence},
	}
	for _, file := range []string{"pools", "outcomes", "comparisons", "retention"} {
		cases["dropped row of "+file] = struct {
			change func(*testing.T, *storedRun)
			code   string
		}{func(_ *testing.T, s *storedRun) { s.lines(file+".jsonl", first) }, CodeEvidence}
	}
	for file, code := range map[string]string{"pools": CodeInputChanged, "vectors": CodeInputChanged, "comparisons": CodeInputChanged, "outcomes": CodeEvidence, "retention": CodeEvidence} {
		cases["order of "+file] = struct {
			change func(*testing.T, *storedRun)
			code   string
		}{func(_ *testing.T, s *storedRun) { s.lines(file+".jsonl", reversed) }, code}
	}
	for i, kind := range []string{"pools", "replay", "comparisons", "retention"} {
		cases["flipped "+kind+" gate"] = struct {
			change func(*testing.T, *storedRun)
			code   string
		}{func(t *testing.T, s *storedRun) {
			gates := s.gates(t)
			at := slices.IndexFunc(gates, func(g GateResult) bool { return g.Gate == kind })
			require.GreaterOrEqual(t, at, i)
			gates[at].Pass, gates[at].Reason = false, kind
			s.field(t, "gates", gates)
		}, CodeEvidence}
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := newStoredRun(t)
			tc.change(t, s)
			decoded, err := s.decode(t)
			require.Equal(t, tc.code, Code(err), "%v", err)
			require.Equal(t, tc.code != "", len(decoded.Gates) == 0)
		})
	}
}
