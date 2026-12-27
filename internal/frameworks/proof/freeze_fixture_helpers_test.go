//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/stretchr/testify/require"
)

func parseRegistry(raw []byte) (*registry.Registry, error) {
	return registry.ParseForCapture(bytes.NewReader(raw), parse.Default())
}

func readJSONL[T any](t *testing.T, path string) []T {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var rows []T
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var row T
		require.NoError(t, json.Unmarshal(line, &row))
		rows = append(rows, row)
	}
	return rows
}

func encodeJSONL[T any](t *testing.T, rows []T) []byte {
	t.Helper()
	var buf bytes.Buffer
	for _, row := range rows {
		raw, err := json.Marshal(row)
		require.NoError(t, err)
		buf.Write(raw)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

func canonicalBuildRecipe2(t *testing.T, schemaVersion int) map[string]any {
	t.Helper()
	hash, err := schema.SchemaSHA256(schemaVersion, embedding.DocumentRecipe1().Dimensions)
	require.NoError(t, err)
	lexRuntime := map[string]string{"go": runtime.Version(), "golang.org/x/text": ""}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == "golang.org/x/text" {
				if dep.Replace != nil {
					dep = dep.Replace
				}
				lexRuntime["golang.org/x/text"] = dep.Version
			}
		}
	}
	law := retrieval.Recipe3()
	return map[string]any{
		"name":    "build",
		"version": 2,
		"parameters": map[string]any{
			"schema_version": schemaVersion, "schema_sha256": hash,
			"dense_recipe": steprecipe.Dense(), "lexical_recipe": lexical.Recipe1(),
			"gap_kinds": steprecipe.GapKinds(), "loader_version": 2,
			"source_provenance": "source-selection/2",
			"lexical_runtime":   lexRuntime,
			"retrieval_recipe": map[string]any{
				"version": 2, "status": "placeholder",
				"dense_depth": law.DenseDepth, "lexical_depth": law.LexicalDepth,
				"rrf": law.RRF,
				"abstention": map[string]any{
					"statistic": "first-hit-best-permitted-cosine", "threshold": 0.5297041131124263,
					"status": "bootstrap-from-law",
				},
				"source": map[string]any{
					"release": "vn/20261115_3", "recipe_version": 3,
					"calibration_sha256": "9264612fa2d933e3f0b1ee451e7707598192f9c66ed52224d48a9a327ca65113",
				},
			},
			"calibration":       "public-free-only-open/2",
			"query_recipe_hash": embedding.QueryRecipe1().Hash(),
		},
	}
}

func measuredRetrieval2(threshold float64, calSHA string) map[string]any {
	law := retrieval.Recipe3()
	return map[string]any{
		"version": 2, "status": "measured",
		"dense_depth": law.DenseDepth, "lexical_depth": law.LexicalDepth,
		"rrf": law.RRF,
		"abstention": map[string]any{
			"statistic":          "first-hit-best-permitted-cosine",
			"threshold":          threshold,
			"calibration_sha256": calSHA,
			"status":             "measured",
		},
		"source": map[string]any{
			"release": "vn/20261115_3", "recipe_version": 3,
			"calibration_sha256": "9264612fa2d933e3f0b1ee451e7707598192f9c66ed52224d48a9a327ca65113",
		},
	}
}

func calibrateFixture(t *testing.T, buildDir string, retrievalRecipe any, cases []build.GoldenCase, caseHash string) (string, *float64) {
	t.Helper()
	draftRaw, err := json.Marshal(retrievalRecipe)
	require.NoError(t, err)
	draft, err := steprecipe.DecodeRetrieval(draftRaw)
	require.NoError(t, err)
	calHash := steprecipe.CalibrationHash(draft, steprecipe.Dense(), lexical.Recipe1())
	calRec, err := build.CalibrateCases(t.Context(), syntheticCalEngine{hash: calHash}, cases, caseHash)
	require.NoError(t, err)
	calRaw, err := json.Marshal(calRec)
	require.NoError(t, err)
	calRaw = append(calRaw, '\n')
	writePrivate(t, filepath.Join(buildDir, "calibration.json"), calRaw)
	return sum(calRaw), &calRec.Threshold
}

func evalStepRecipe() map[string]any {
	return map[string]any{
		"name":    "evaluate",
		"version": 2,
		"parameters": map[string]any{
			"limit": 8, "metrics": 1, "invariant": 5, "restored_edges": 1,
			"downstream": 1, "floors": 1, "previous_report": "paired-cases/2",
		},
	}
}

func identityModel(rel string, codes []string, controls []build.Control) downstream.Identity {
	id := downstream.Identity{Header: downstream.IdentityHeader{Version: downstream.FormatVersion, Rel: rel, LawBasis: map[string]string{}}}
	url := "https://example.invalid/license"
	for i, code := range codes {
		id.Versions = append(id.Versions, downstream.VersionRecord{
			ID: downstream.VersionKey{Code: code, Version: "v1"}, Name: "Invented " + code, Publisher: "Invented",
			Language: "en", Ordinal: i + 1, Access: "free", LicenceKind: "cc0", LicenceURL: &url,
		})
	}
	for _, c := range controls {
		var parent *downstream.ControlKey
		if c.Parent != nil {
			parent = &downstream.ControlKey{Code: c.Code, Version: c.Version, Citation: *c.Parent}
		}
		var amends *downstream.ControlKey
		if c.Amends != nil {
			amends = &downstream.ControlKey{Code: c.Code, Version: c.Version, Citation: *c.Amends}
		}
		titleVal := ""
		if c.Title != nil {
			titleVal = *c.Title
		}
		notes := c.Notes
		if notes == nil {
			notes = []string{}
		}
		tables := c.Tables
		if tables == nil {
			tables = []string{}
		}
		id.Controls = append(id.Controls, downstream.ControlRecord{
			ID:          downstream.ControlKey{Code: c.Code, Version: c.Version, Citation: c.Citation},
			ControlKind: c.Kind, Parent: parent, Ordinal: c.Ordinal + 1, Status: c.Status,
			Title:  downstream.ControlTitle{Value: titleVal, Terms: downstream.TitleTermsPending},
			Amends: amends,
			Text:   &downstream.ControlText{TitleOriginal: c.TitleOriginal, Body: c.Body, Notes: notes, Tables: tables},
		})
	}
	return id
}

func buildReportBytes(t *testing.T, rel string, codes []string, cases []build.GoldenCase, dump, buildJSON, identity, changes []byte, prevDown any, caseHash, calSHA string, threshold *float64, recipeHashes map[string]string, bootstrap bool, f *freezeFixture) []byte {
	t.Helper()
	var reviewSHA string
	var pubFloorRaw, licFloorRaw []byte
	if !f.caseless {
		reviewRaw, err := os.ReadFile(filepath.Join(f.work, rel, "snapshot", "trachuan", "golden-review.yaml"))
		require.NoError(t, err)
		reviewSHA = sum(reviewRaw)
		pubFloorRaw, err = os.ReadFile(filepath.Join(f.work, rel, "snapshot", "sources", "frameworks-floors.yaml"))
		require.NoError(t, err)
		licFloorRaw, err = os.ReadFile(filepath.Join(f.work, rel, "snapshot", "trachuan", "floors.yaml"))
		require.NoError(t, err)
	}
	results := make([]build.CaseResult, 0, len(cases))
	for _, c := range cases {
		var outcome map[string]build.CaseOutcome
		if c.Negative {
			outcome = map[string]build.CaseOutcome{"open": {Abstention: "abstained", NearHits: []build.NearHit{}}}
		} else {
			hit := build.CaseOutcome{Rank: 1, Abstention: "answered", NearHits: []build.NearHit{}, CurrentHits: 1, FrameworkHits: 1}
			outcome = map[string]build.CaseOutcome{"open": hit, "filtered": hit}
		}
		res := build.CaseResult{
			ID: c.ID, Adjudication: c.Adjudication, Target: c.Target,
			Code: c.Code, Version: c.Version, Access: c.Access, Negative: c.Negative,
			Results:  map[string]map[string]build.CaseOutcome{"free-only": outcome, "full": outcome},
			CaseSets: map[string]map[string]build.CaseOutcome{"public": outcome, "licensed": outcome},
			Filter:   map[string]string{},
		}
		res.Filter["public"] = build.CaseFilter(res, "public")
		res.Filter["licensed"] = build.CaseFilter(res, "licensed")
		results = append(results, res)
	}
	versions := map[string]int{}
	for _, code := range codes {
		versions[code] = 1
	}
	caseSets := map[string]build.CaseSetMetrics{
		"public":   build.ComputeMetrics(results, "public", versions),
		"licensed": build.ComputeMetrics(results, "licensed", versions),
	}
	callers, cov := build.InvariantCallers(nil)
	inv := build.InvariantResult{MixedCoverage: cov, Pass: true}
	for _, name := range callers {
		c := build.InvariantCaller{Caller: name, Calibration: "not_applicable", Classes: map[string]build.InvariantClass{}, Pass: true}
		for _, class := range build.InvariantClasses() {
			c.Classes[class] = build.InvariantClass{Status: "not_applicable", Pass: true}
		}
		inv.Callers = append(inv.Callers, c)
	}
	floorRefRel, floorRefSHA := "20981231", "1111111111111111111111111111111111111111111111111111111111111111"
	if !bootstrap {
		floorRefRel, floorRefSHA = activeRel, sum(f.report)
	}
	makeFloor := func(raw []byte, pct int) any {
		if f.caseless {
			return build.FloorResult{Status: "no_baseline", Checks: []build.FloorCheck{}}
		}
		one := 1.0
		return map[string]any{
			"status": "evaluated", "sha256": sum(raw), "pass": true,
			"baseline": map[string]any{"release": floorRefRel, "report_sha256": floorRefSHA},
			"checks": []map[string]any{
				{"metric": "open.recall_at_8", "percent": pct, "actual": one, "pass": true},
				{"metric": "open.mrr_at_8", "percent": pct, "actual": one, "pass": true},
				{"metric": "filtered.recall_at_8", "percent": pct, "actual": one, "pass": true},
				{"metric": "filtered.mrr_at_8", "percent": pct, "actual": one, "pass": true},
				{"metric": "abstention_balanced_accuracy", "percent": pct, "actual": one, "pass": true},
			},
		}
	}
	var prev any
	prevDiff := map[string]any{
		"status": "not_applicable", "reason": "The previous signed report input is absent.", "pass": true,
		"case_sets": map[string]any{},
		"case_set_changes": map[string]any{
			"added": nil, "removed": nil, "rejected": nil, "retargeted": nil,
			"no_longer_accepted": nil, "newly_in_release": nil, "newly_in_release_versions": nil,
		},
	}
	if !bootstrap {
		prev = map[string]any{"rel": activeRel, "report_sha256": sum(f.report)}
		metricNoise := "Small case sets: one case can move a metric by several percentage points; abstention is biased by calibration on the scored public case set."
		oneMetric := map[string]any{"status": "available", "numerator": 1.0, "denominator": 1, "value": 1.0, "noise": metricNoise}
		modeDiff := map[string]any{
			"case_ids": []string{"c1"}, "previous_recall_at_8": oneMetric, "current_recall_at_8": oneMetric,
			"previous_mrr_at_8": oneMetric, "current_mrr_at_8": oneMetric, "lost_hits": []any{}, "pass": true,
		}
		prevDiff = map[string]any{
			"status": "evaluated", "reason": "", "pass": true,
			"case_set_changes": map[string]any{
				"added": []any{}, "removed": []any{}, "rejected": []any{}, "retargeted": []any{},
				"no_longer_accepted": []any{}, "newly_in_release": []any{}, "newly_in_release_versions": []any{},
			},
			"case_sets": map[string]any{
				"public":   map[string]any{"caller": "free-only", "modes": map[string]any{"open": modeDiff, "filtered": modeDiff}},
				"licensed": map[string]any{"caller": "full", "modes": map[string]any{"open": modeDiff, "filtered": modeDiff}},
			},
		}
	}
	status := "measured"
	if f.caseless {
		status = "placeholder"
	}
	reportObj := map[string]any{
		"version": 1, "rel": rel, "dump_sha256": sum(dump), "build_manifest_sha256": sum(buildJSON),
		"recipe_hashes": recipeHashes, "case_file_sha256": caseHash, "review_sha256": reviewSHA,
		"case_counts": build.CountGoldenCases(cases), "calibration_sha256": calSHA, "threshold": threshold,
		"noise":                   "Small case sets: one case moves recall by several percentage points. Abstention is biased by calibration on the scored public case set.",
		"restored":                true,
		"cases":                   results,
		"case_sets":               caseSets,
		"invariant":               inv,
		"gap_totals":              []any{},
		"retrieval_recipe_status": status,
		"restored_edges":          map[string]any{"edge_count": 0, "evidence_count": 0, "law_basis_count": 0, "pass": true},
		"downstream":              map[string]any{"version": downstream.FormatVersion, "identity_sha256": sum(identity), "changes_sha256": sum(changes), "previous": prevDown, "pass": true},
		"floors":                  map[string]any{"public": makeFloor(pubFloorRaw, 50), "licensed": makeFloor(licFloorRaw, 60)},
		"previous":                prev,
		"previous_diff":           prevDiff,
		"quality_pass":            !f.caseless,
	}
	raw, err := json.Marshal(reportObj)
	require.NoError(t, err)
	return append(raw, '\n')
}

func signedManifest(t *testing.T, report, identity, dump, buildJSON []byte) releaseverify.Manifest {
	t.Helper()
	raw, err := json.Marshal(steprecipe.Dense())
	require.NoError(t, err)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var dense map[string]any
	require.NoError(t, decoder.Decode(&dense))
	var built struct {
		RetrievalRecipe json.RawMessage `json:"retrieval_recipe"`
	}
	require.NoError(t, json.Unmarshal(buildJSON, &built))
	decoder = json.NewDecoder(bytes.NewReader(built.RetrievalRecipe))
	decoder.UseNumber()
	var retrieval map[string]any
	require.NoError(t, decoder.Decode(&retrieval))
	return releaseverify.Manifest{
		"rel": activeRel, "sequence": json.Number("7"), "build_artifact_sha256": sum(buildJSON),
		"report":     map[string]any{"sha256": sum(report), "quality_pass": true},
		"dump":       map[string]any{"object": "frameworks/" + activeRel + "/frameworks.dump", "sha256": sum(dump), "size": json.Number(fmt.Sprint(len(dump)))},
		"downstream": map[string]any{"version": json.Number("1"), "identity_sha256": sum(identity), "changes_sha256": strings.Repeat("0", 64)},
		"recipes":    map[string]any{"dense": dense, "retrieval": retrieval},
	}
}
