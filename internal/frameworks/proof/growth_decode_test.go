//go:build frameworksproof

package proof

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func minimalServiceFixtureMap() map[string]any {
	return map[string]any{
		"version":  1,
		"name":     "free",
		"embedder": "service",
		"editions": []any{
			map[string]any{
				"id":              "free-a-1",
				"code":            "fw-free-a",
				"version":         "1",
				"amends":          "",
				"name":            "Invented Free A",
				"publisher":       "Invented",
				"language":        "en",
				"access":          "free",
				"license_kind":    "public-domain",
				"license_url":     "https://example.invalid/free-a",
				"released":        "2099-01-01",
				"ordinal":         1,
				"aliases":         []any{"free a guide"},
				"citation_scheme": "oscal-catalog",
				"parser_id":       "nist-oscal-800-53",
				"parser_revision": "1",
				"first_edition":   false,
				"controls": []any{
					map[string]any{"citation": "A", "kind": "family", "parent": "", "title": "Family A", "publisher_title": "Family A", "body": "", "status": "active", "vector": []any{}},
					map[string]any{"citation": "A-1", "kind": "control", "parent": "A", "title": "Quartz policy", "publisher_title": "Quartz policy", "body": "Invented quartz policy body.", "status": "active", "vector": []any{}},
				},
			},
			map[string]any{
				"id":              "free-b-1",
				"code":            "fw-free-b",
				"version":         "1",
				"amends":          "",
				"name":            "Invented Free B",
				"publisher":       "Invented",
				"language":        "en",
				"access":          "free",
				"license_kind":    "public-domain",
				"license_url":     "https://example.invalid/free-b",
				"released":        "2099-01-02",
				"ordinal":         1,
				"aliases":         []any{},
				"citation_scheme": "oscal-catalog",
				"parser_id":       "nist-oscal-800-53",
				"parser_revision": "1",
				"first_edition":   false,
				"controls": []any{
					map[string]any{"citation": "B", "kind": "family", "parent": "", "title": "Family B", "publisher_title": "Family B", "body": "", "status": "active", "vector": []any{}},
					map[string]any{"citation": "B-1", "kind": "control", "parent": "B", "title": "Granite policy", "publisher_title": "Granite policy", "body": "Invented granite policy body.", "status": "active", "vector": []any{}},
				},
			},
		},
		"base": []any{"free-a-1"},
		"orders": []any{
			map[string]any{
				"name": "single",
				"steps": []any{
					map[string]any{"prefix": "with_b", "add": []any{"free-b-1"}},
				},
			},
		},
		"calibration_cases": []any{
			map[string]any{"id": "cal-pos", "question": "quartz policy calibration", "negative": false, "code": "fw-free-a", "version": "1", "citation": "A-1", "vector": []any{}},
			map[string]any{"id": "cal-neg", "question": "nebula calibration absent", "negative": true, "code": "", "version": "", "citation": "", "vector": []any{}},
		},
		"probes": []any{
			map[string]any{
				"id":       "probe-free",
				"caller":   "free-only",
				"grants":   []any{},
				"question": "quartz policy check",
				"limit":    8,
				"filters":  map[string]any{"frameworks": []any{"fw-free-a"}},
				"prefixes": []any{"base", "with_b"},
				"modes":    []any{"open", "filtered"},
				"vector":   []any{},
			},
		},
		"expectations": []any{
			map[string]any{"probe_id": "probe-free", "prefix": "base", "mode": "open", "expected_route": "ranked", "pins": []any{}, "targets": []any{map[string]any{"handle": "fw:fw-free-a:1#A-1", "max_rank": 1}}, "decision": "answered"},
			map[string]any{"probe_id": "probe-free", "prefix": "base", "mode": "filtered", "expected_route": "ranked", "pins": []any{}, "targets": []any{map[string]any{"handle": "fw:fw-free-a:1#A-1", "max_rank": 1}}, "decision": "answered"},
			map[string]any{"probe_id": "probe-free", "prefix": "with_b", "mode": "open", "expected_route": "ranked", "pins": []any{}, "targets": []any{map[string]any{"handle": "fw:fw-free-a:1#A-1", "max_rank": 1}}, "decision": "answered"},
			map[string]any{"probe_id": "probe-free", "prefix": "with_b", "mode": "filtered", "expected_route": "ranked", "pins": []any{}, "targets": []any{map[string]any{"handle": "fw:fw-free-a:1#A-1", "max_rank": 1}}, "decision": "answered"},
		},
	}
}

type nullCase struct {
	name string
	path []any
	want error
}

func nullCases() []nullCase {
	return []nullCase{
		{"null editions", []any{"editions"}, errGrowthFixtureHasNullCollection},
		{"null base", []any{"base"}, errGrowthFixtureHasNullCollection},
		{"null orders", []any{"orders"}, errGrowthFixtureHasNullCollection},
		{"null calibration cases", []any{"calibration_cases"}, errGrowthFixtureHasNullCollection},
		{"null probes", []any{"probes"}, errGrowthFixtureHasNullCollection},
		{"null expectations", []any{"expectations"}, errGrowthFixtureHasNullCollection},
		{"null aliases", []any{"editions", 0, "aliases"}, errGrowthEditionHasNullCollection},
		{"null controls", []any{"editions", 0, "controls"}, errGrowthEditionHasNullCollection},
		{"null control vector", []any{"editions", 0, "controls", 0, "vector"}, errGrowthControlHasNullVector},
		{"null steps", []any{"orders", 0, "steps"}, errGrowthOrderHasNullSteps},
		{"null additions", []any{"orders", 0, "steps", 0, "add"}, errGrowthStepHasNullAdditions},
		{"null calibration vector", []any{"calibration_cases", 0, "vector"}, errGrowthCalibrationCaseHasNullVector},
		{"null grants", []any{"probes", 0, "grants"}, errGrowthProbeHasNullCollection},
		{"null filters", []any{"probes", 0, "filters"}, errGrowthProbeHasNullCollection},
		{"null prefixes", []any{"probes", 0, "prefixes"}, errGrowthProbeHasNullCollection},
		{"null modes", []any{"probes", 0, "modes"}, errGrowthProbeHasNullCollection},
		{"null probe vector", []any{"probes", 0, "vector"}, errGrowthProbeHasNullCollection},
		{"null pins", []any{"expectations", 0, "pins"}, errGrowthExpectationHasNullCollection},
		{"null targets", []any{"expectations", 0, "targets"}, errGrowthExpectationHasNullCollection},
	}
}

func setNull(t *testing.T, raw []byte, path []any) []byte {
	t.Helper()
	var root any
	require.NoError(t, json.Unmarshal(raw, &root))
	node := root
	for _, step := range path[:len(path)-1] {
		switch key := step.(type) {
		case string:
			node = node.(map[string]any)[key]
		case int:
			node = node.([]any)[key]
		}
	}
	node.(map[string]any)[path[len(path)-1].(string)] = nil
	out, err := json.Marshal(root)
	require.NoError(t, err)
	return out
}

func setValue(t *testing.T, m map[string]any, path []any, value any) {
	t.Helper()
	var node any = m
	for _, step := range path[:len(path)-1] {
		switch key := step.(type) {
		case string:
			node = node.(map[string]any)[key]
		case int:
			node = node.([]any)[key]
		}
	}
	node.(map[string]any)[path[len(path)-1].(string)] = value
}

func TestGrowthFixture_ErrorsNeverEchoInputValues(t *testing.T) {
	const marker = "PRIVATE_MARKER"
	probe := func(field string) []any { return []any{"probes", 0, field} }
	expectation := func(field string) []any { return []any{"expectations", 0, field} }
	edition := func(field string) []any { return []any{"editions", 0, field} }
	control := func(field string) []any { return []any{"editions", 0, "controls", 1, field} }
	cases := []struct {
		name  string
		path  []any
		value any
		extra func(map[string]any)
	}{
		{"name", []any{"name"}, marker, nil},
		{"embedder", []any{"embedder"}, marker, nil},
		{"base", []any{"base"}, []any{marker}, nil},
		{"edition id", edition("id"), marker, nil},
		{"edition code", edition("code"), marker, nil},
		{"edition version", edition("version"), marker, nil},
		{"edition access", edition("access"), marker, nil},
		{"edition released", edition("released"), marker, nil},
		{"edition aliases", edition("aliases"), []any{marker, marker}, nil},
		{"edition citation scheme", edition("citation_scheme"), marker, nil},
		{"edition parser", edition("parser_id"), marker, nil},
		{"control citation", control("citation"), marker, nil},
		{"control status", control("status"), marker, nil},
		{"control kind", control("kind"), marker, nil},
		{"control parent", control("parent"), marker, nil},
		{"order name", []any{"orders", 0, "name"}, marker, nil},
		{"step prefix", []any{"orders", 0, "steps", 0, "prefix"}, marker, nil},
		{"step add", []any{"orders", 0, "steps", 0, "add"}, []any{marker}, nil},
		{"calibration id", []any{"calibration_cases", 0, "id"}, marker, nil},
		{"calibration code", []any{"calibration_cases", 0, "code"}, marker, nil},
		{"probe id", probe("id"), marker, nil},
		{"probe caller", probe("caller"), marker, nil},
		{"probe grant", probe("grants"), []any{marker}, func(m map[string]any) { setValue(t, m, probe("caller"), "mixed") }},
		{"probe filter value", probe("filters"), map[string]any{"frameworks": []any{marker}}, nil},
		{"probe filter key", probe("filters"), map[string]any{marker: []any{"fw-free-a"}}, nil},
		{"probe prefix", probe("prefixes"), []any{marker}, nil},
		{"probe mode", probe("modes"), []any{marker}, nil},
		{"expectation probe", expectation("probe_id"), marker, nil},
		{"expectation prefix", expectation("prefix"), marker, nil},
		{"expectation mode", expectation("mode"), marker, nil},
		{"expectation route", expectation("expected_route"), marker, nil},
		{"expectation decision", expectation("decision"), marker, nil},
		{"expectation pin", expectation("pins"), []any{marker}, func(m map[string]any) { setValue(t, m, expectation("expected_route"), "pin") }},
		{"expectation target", expectation("targets"), []any{map[string]any{"handle": marker, "max_rank": 1}}, nil},
		{"unknown top key", []any{marker}, 1, nil},
		{"unknown nested key", edition(marker), 1, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := minimalServiceFixtureMap()
			if tc.extra != nil {
				tc.extra(m)
			}
			setValue(t, m, tc.path, tc.value)
			raw, err := json.Marshal(m)
			require.NoError(t, err)
			_, decodeErr := DecodeGrowthFixture(raw, GrowthEmbedderService)
			require.Error(t, decodeErr)
			require.NotContains(t, decodeErr.Error(), marker)
			require.NotContains(t, strings.ToLower(decodeErr.Error()), strings.ToLower(marker))
		})
	}
}

func TestGrowthFixture_EmbeddedValid(t *testing.T) {
	embedded := EmbeddedGrowthFixtures()
	raw, ok := embedded["growth.json"]
	require.True(t, ok)
	require.NotEmpty(t, raw)
	raw[0] = 'X'
	again := EmbeddedGrowthFixtures()
	require.NotEqual(t, byte('X'), again["growth.json"][0])

	fixture, loadedRaw, err := LoadEmbeddedGrowthFixture()
	require.NoError(t, err)
	require.Equal(t, again["growth.json"], loadedRaw)
	require.Equal(t, 1, fixture.Version)
	require.Equal(t, "growth", fixture.Name)
	require.Equal(t, "synthetic", fixture.Embedder)
	require.Len(t, fixture.Orders, 2)
	require.Len(t, fixture.Prefixes(), 5)
	require.NotEmpty(t, fixture.EqualPoolPairs())

	families, err := fixture.ExpectedFamilies("base")
	require.NoError(t, err)
	linuxCount, k8sCount := 0, 0
	for _, pair := range families {
		switch pair[1] {
		case "cis:linux":
			linuxCount++
		case "cis:kubernetes":
			k8sCount++
		}
	}
	require.Greater(t, linuxCount, 8)
	require.Greater(t, k8sCount, 8)

	freeProbes := 0
	for _, probe := range fixture.Probes {
		if probe.Caller == "free-only" {
			freeProbes++
		}
		for _, prefix := range probe.Prefixes {
			for _, mode := range probe.Modes {
				_, found := fixture.Expectation(probe.ID, prefix, mode)
				require.True(t, found, "missing expectation %s/%s/%s", probe.ID, prefix, mode)
			}
		}
	}
	require.Greater(t, freeProbes, 0)

	wantLinuxReplacements := []string{
		"fw:cisbenchrhel-b:v1.0.0#1.1",
		"fw:cisbenchrhel-c:v1.0.0#1.1",
		"fw:cisbenchubuntu-a:v1.0.0#1.1",
		"fw:cisbenchubuntu-b:v1.0.0#1.1",
	}
	wantK8sReplacements := []string{
		"fw:cisbencheks-a:v1.0.0#1.1",
		"fw:cisbencheks-b:v1.0.0#1.1",
		"fw:cisbenchaks-a:v1.0.0#1.1",
		"fw:cisbenchoke-a:v1.0.0#1.1",
	}
	for _, prefix := range fixture.Prefixes() {
		linuxExp, ok := fixture.Expectation("crowded-linux-replaced", prefix.Name, "filtered")
		require.True(t, ok)
		linuxHandles := map[string]int{}
		for _, target := range linuxExp.Targets {
			linuxHandles[target.Handle] = target.MaxRank
		}
		for _, handle := range wantLinuxReplacements {
			rank, exists := linuxHandles[handle]
			require.True(t, exists, "missing linux replacement %s on %s", handle, prefix.Name)
			require.LessOrEqual(t, rank, 4)
		}
		k8sExp, ok := fixture.Expectation("crowded-k8s-replaced", prefix.Name, "filtered")
		require.True(t, ok)
		k8sHandles := map[string]int{}
		for _, target := range k8sExp.Targets {
			k8sHandles[target.Handle] = target.MaxRank
		}
		for _, handle := range wantK8sReplacements {
			rank, exists := k8sHandles[handle]
			require.True(t, exists, "missing k8s replacement %s on %s", handle, prefix.Name)
			require.LessOrEqual(t, rank, 8)
		}
	}
}

func TestGrowthFixture_ServiceShapeValid(t *testing.T) {
	raw, err := json.Marshal(minimalServiceFixtureMap())
	require.NoError(t, err)
	fixture, err := DecodePrivateFreeFixture(raw)
	require.NoError(t, err)
	require.Equal(t, "free", fixture.Name)
	require.Equal(t, GrowthEmbedderService, fixture.Embedder)
	require.Len(t, fixture.Prefixes(), 2)
}

func TestGrowthFixture_RejectsEmbedderModeMismatch(t *testing.T) {
	serviceRaw, err := json.Marshal(minimalServiceFixtureMap())
	require.NoError(t, err)
	_, err = DecodeGrowthFixture(serviceRaw, GrowthEmbedderSynthetic)
	require.Error(t, err)
	_, err = DecodeGrowthFixture(serviceRaw, "")
	require.Error(t, err)
	_, err = DecodeGrowthFixture(serviceRaw, "other")
	require.Error(t, err)

	syntheticRaw := EmbeddedGrowthFixtures()["growth.json"]
	_, err = DecodePrivateFreeFixture(syntheticRaw)
	require.Error(t, err)
	_, err = DecodeGrowthFixture(syntheticRaw, GrowthEmbedderService)
	require.Error(t, err)
}

func TestGrowthFixture_RejectsMalformedJSON(t *testing.T) {
	cases := []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"unknown top key", func(b []byte) []byte {
			var m map[string]any
			require.NoError(t, json.Unmarshal(b, &m))
			m["extra"] = true
			out, err := json.Marshal(m)
			require.NoError(t, err)
			return out
		}},
		{"missing top key", func(b []byte) []byte {
			var m map[string]any
			require.NoError(t, json.Unmarshal(b, &m))
			delete(m, "embedder")
			out, err := json.Marshal(m)
			require.NoError(t, err)
			return out
		}},
		{"unknown nested key", func(b []byte) []byte {
			var m map[string]any
			require.NoError(t, json.Unmarshal(b, &m))
			m["probes"].([]any)[0].(map[string]any)["extra"] = 1
			out, err := json.Marshal(m)
			require.NoError(t, err)
			return out
		}},
		{"case-folded key", func(b []byte) []byte {
			return []byte(strings.Replace(string(b), `"version":1`, `"Version":1`, 1))
		}},
		{"duplicate key", func(b []byte) []byte {
			return []byte(strings.Replace(string(b), `"version":1`, `"version":1,"version":1`, 1))
		}},
		{"trailing data", func(b []byte) []byte {
			return append(append([]byte{}, b...), []byte(" {}")...)
		}},
		{"wrong version", func(b []byte) []byte {
			var m map[string]any
			require.NoError(t, json.Unmarshal(b, &m))
			m["version"] = 2
			out, err := json.Marshal(m)
			require.NoError(t, err)
			return out
		}},
		{"wrong version type", func(b []byte) []byte {
			var m map[string]any
			require.NoError(t, json.Unmarshal(b, &m))
			m["version"] = "1"
			out, err := json.Marshal(m)
			require.NoError(t, err)
			return out
		}},
		{"invalid embedder", func(b []byte) []byte {
			var m map[string]any
			require.NoError(t, json.Unmarshal(b, &m))
			m["embedder"] = "other"
			out, err := json.Marshal(m)
			require.NoError(t, err)
			return out
		}},
		{"service with synthetic vector", func(b []byte) []byte {
			var m map[string]any
			require.NoError(t, json.Unmarshal(b, &m))
			m["probes"].([]any)[0].(map[string]any)["vector"] = []any{map[string]any{"dim": 0, "weight": 1.0}}
			out, err := json.Marshal(m)
			require.NoError(t, err)
			return out
		}},
		{"synthetic missing vector", func(b []byte) []byte {
			var m map[string]any
			require.NoError(t, json.Unmarshal(b, &m))
			m["embedder"] = "synthetic"
			out, err := json.Marshal(m)
			require.NoError(t, err)
			return out
		}},
	}
	want := map[string]error{
		"unknown top key":               errGrowthUnknownKey,
		"missing top key":               errGrowthKeyOrTypeMismatch,
		"unknown nested key":            errGrowthUnknownKey,
		"case-folded key":               errGrowthKeyOrTypeMismatch,
		"duplicate key":                 errGrowthJSON,
		"trailing data":                 errGrowthJSON,
		"wrong version":                 errGrowthUnsupportedGrowthFixtureVersion,
		"wrong version type":            errGrowthDecode,
		"invalid embedder":              errGrowthFixtureEmbedderDoesNotMatchExpected,
		"service with synthetic vector": errGrowthServiceEmbedderForbidsSyntheticVectorWeights,
		"synthetic missing vector":      errGrowthSyntheticEmbedderRequiresVectorWeights,
	}
	for _, nc := range nullCases() {
		want[nc.name] = nc.want
		path := nc.path
		cases = append(cases, struct {
			name   string
			mutate func([]byte) []byte
		}{nc.name, func(b []byte) []byte { return setNull(t, b, path) }})
	}
	require.Len(t, want, len(cases))
	base, err := json.Marshal(minimalServiceFixtureMap())
	require.NoError(t, err)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expected := GrowthEmbedderService
			if tc.name == "synthetic missing vector" {
				expected = GrowthEmbedderSynthetic
			}
			_, decodeErr := DecodeGrowthFixture(tc.mutate(base), expected)
			require.ErrorIs(t, decodeErr, want[tc.name])
		})
	}
}

func TestGrowthFixture_RejectsSemanticViolations(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"missing expectation", func(m map[string]any) {
			exps := m["expectations"].([]any)
			m["expectations"] = exps[:len(exps)-1]
		}},
		{"duplicate expectation", func(m map[string]any) {
			exps := m["expectations"].([]any)
			m["expectations"] = append(exps, exps[0])
		}},
		{"extra expectation", func(m map[string]any) {
			exps := m["expectations"].([]any)
			m["expectations"] = append(exps, map[string]any{"probe_id": "probe-free", "prefix": "unknown", "mode": "open", "expected_route": "ranked", "pins": []any{}, "targets": []any{map[string]any{"handle": "fw:fw-free-a:1#A-1", "max_rank": 1}}, "decision": "answered"})
		}},
		{"calibration probe id collision", func(m map[string]any) {
			m["probes"].([]any)[0].(map[string]any)["id"] = "cal-pos"
			for _, raw := range m["expectations"].([]any) {
				raw.(map[string]any)["probe_id"] = "cal-pos"
			}
		}},
		{"calibration probe question collision", func(m map[string]any) {
			m["probes"].([]any)[0].(map[string]any)["question"] = "  quartz policy calibration "
		}},
		{"filtered without filters", func(m map[string]any) {
			m["probes"].([]any)[0].(map[string]any)["filters"] = map[string]any{}
		}},
		{"filter absent from prefix", func(m map[string]any) {
			m["probes"].([]any)[0].(map[string]any)["filters"] = map[string]any{"frameworks": []any{"fw-free-b"}}
		}},
		{"pin route empty pins", func(m map[string]any) {
			m["expectations"].([]any)[0].(map[string]any)["expected_route"] = "pin"
		}},
		{"ranked route with pins", func(m map[string]any) {
			m["expectations"].([]any)[0].(map[string]any)["pins"] = []any{"fw:fw-free-a:1#A-1"}
		}},
		{"abstained with targets", func(m map[string]any) {
			m["expectations"].([]any)[0].(map[string]any)["decision"] = "abstained"
		}},
		{"answered without targets", func(m map[string]any) {
			m["expectations"].([]any)[0].(map[string]any)["targets"] = []any{}
		}},
		{"target absent from prefix", func(m map[string]any) {
			m["expectations"].([]any)[0].(map[string]any)["targets"] = []any{map[string]any{"handle": "fw:fw-free-b:1#B-1", "max_rank": 1}}
		}},
		{"filtered target excluded by framework filter", func(m map[string]any) {
			m["expectations"].([]any)[3].(map[string]any)["targets"] = []any{map[string]any{"handle": "fw:fw-free-b:1#B-1", "max_rank": 1}}
		}},
		{"filtered pin excluded by framework filter", func(m map[string]any) {
			exp := m["expectations"].([]any)[3].(map[string]any)
			exp["expected_route"] = "pin"
			exp["pins"] = []any{"fw:fw-free-b:1#B-1"}
		}},
		{"filtered target excluded by version filter", func(m map[string]any) {
			m["probes"].([]any)[0].(map[string]any)["filters"] = map[string]any{"versions": []any{"fw:fw-free-a:1"}}
			m["expectations"].([]any)[3].(map[string]any)["targets"] = []any{map[string]any{"handle": "fw:fw-free-b:1#B-1", "max_rank": 1}}
		}},
		{"real parser override on cis", func(m map[string]any) {
			ed := m["editions"].([]any)[1].(map[string]any)
			ed["access"] = "licensed"
			ed["code"] = "cisbenchubuntu-synth"
			ed["citation_scheme"] = "cis-benchmark"
			ed["parser_id"] = "cisbenchgcpfoundation-v5-0-1-pdf"
			ed["first_edition"] = true
			ed["controls"].([]any)[0].(map[string]any)["citation"] = "1"
			ed["controls"].([]any)[0].(map[string]any)["kind"] = "section"
			ed["controls"].([]any)[1].(map[string]any)["citation"] = "1.1"
			ed["controls"].([]any)[1].(map[string]any)["kind"] = "recommendation"
			ed["controls"].([]any)[1].(map[string]any)["parent"] = "1"
		}},
		{"free cis benchmark", func(m map[string]any) {
			ed := m["editions"].([]any)[1].(map[string]any)
			ed["code"] = "cisbenchubuntu-synth"
			ed["citation_scheme"] = "cis-benchmark"
			ed["parser_id"] = "cisbenchubuntu-synth-1-fixture-pdf"
			ed["first_edition"] = true
			ed["controls"].([]any)[0].(map[string]any)["citation"] = "1"
			ed["controls"].([]any)[0].(map[string]any)["kind"] = "section"
			ed["controls"].([]any)[1].(map[string]any)["citation"] = "1.1"
			ed["controls"].([]any)[1].(map[string]any)["kind"] = "recommendation"
			ed["controls"].([]any)[1].(map[string]any)["parent"] = "1"
		}},
		{"invalid cis citation", func(m map[string]any) {
			ed := m["editions"].([]any)[1].(map[string]any)
			ed["access"] = "licensed"
			ed["code"] = "cisbenchubuntu-synth"
			ed["citation_scheme"] = "cis-benchmark"
			ed["parser_id"] = "cisbenchubuntu-synth-1-fixture-pdf"
			ed["first_edition"] = true
			ed["controls"].([]any)[0].(map[string]any)["citation"] = "1"
			ed["controls"].([]any)[0].(map[string]any)["kind"] = "section"
			ed["controls"].([]any)[1].(map[string]any)["citation"] = "01.1"
			ed["controls"].([]any)[1].(map[string]any)["kind"] = "recommendation"
			ed["controls"].([]any)[1].(map[string]any)["parent"] = "1"
		}},
	}
	want := map[string]error{
		"missing expectation":                          errGrowthMissingExpectations,
		"duplicate expectation":                        errGrowthDuplicateExpectation,
		"extra expectation":                            errGrowthUndeclaredExpectation,
		"calibration probe id collision":               errGrowthInvalidOrCollidingProbeId,
		"calibration probe question collision":         errGrowthInvalidOrCollidingProbeQuestion,
		"filtered without filters":                     errGrowthFilteredProbeRequiresFilters,
		"filter absent from prefix":                    errGrowthFilterAbsentFromPrefixOnProbe,
		"pin route empty pins":                         errGrowthPinRouteRequiresPins,
		"ranked route with pins":                       errGrowthRouteForbidsPins,
		"abstained with targets":                       errGrowthAbstainedExpectationInvalid,
		"answered without targets":                     errGrowthAnsweredExpectationRequiresTargets,
		"target absent from prefix":                    errGrowthInvalidTarget,
		"filtered target excluded by framework filter": errGrowthInvalidTarget,
		"filtered pin excluded by framework filter":    errGrowthInvalidPin,
		"filtered target excluded by version filter":   errGrowthInvalidTarget,
		"real parser override on cis":                  errGrowthCISBenchmarkParserOverridesDefaultEntry,
		"free cis benchmark":                           errGrowthInvalidCISBenchmarkBinding,
		"invalid cis citation":                         errGrowthInvalidCISBenchmarkCitation,
	}
	require.Len(t, want, len(cases))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := minimalServiceFixtureMap()
			tc.mutate(m)
			raw, err := json.Marshal(m)
			require.NoError(t, err)
			_, decodeErr := DecodeGrowthFixture(raw, GrowthEmbedderService)
			require.ErrorIs(t, decodeErr, want[tc.name])
		})
	}
}
