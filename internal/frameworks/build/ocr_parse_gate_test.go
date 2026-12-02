package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func TestParseOCRGate(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		admitted, flagged, fail bool
		gap                     string
	}{
		{name: "clean", admitted: true}, {name: "flagged", admitted: true, flagged: true, gap: "ocr_flagged"}, {name: "blocked", gap: "ocr_blocked"}, {name: "parser error", admitted: true, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte("synthetic pdf")
			count := 1
			calls := 0
			table := parse.Table{"invented": {Revision: "1", SourceSHA: digest(data), Role: "text", Format: "pdf", OCRPages: true, Parse: func(in parse.PDFInputs, _ string, _ *int) (*parse.Result, error) {
				calls++
				require.Equal(t, []string{"one", "", "three"}, in.Layout)
				if tc.fail {
					return nil, errors.New("synthetic parser failure")
				}
				return &parse.Result{Nodes: []parse.Node{{Citation: "A1", CitationNorm: "A1", Kind: "control", Parent: -1, Ordinal: 1}}}, nil
			}}}
			version := registry.Framework{Code: "invented", Version: "1", Access: "free", Parser: "invented", ParseSource: "source.pdf", ExpectedControls: &count, Files: []registry.File{{Path: "source.pdf", Role: "text", Format: "pdf", SHA256: digest(data), Size: int64(len(data))}}}
			capture := &fakeCapture{gateDecisions: map[OCREditionKey]OCRGateDecision{{Code: "invented", Version: "1"}: {Admitted: tc.admitted, Flagged: tc.flagged, Pages: []string{"one", "", "three"}}}}
			frozen := &snapshotParseInputs{registry: &registry.Registry{Frameworks: []registry.Framework{version}}, sources: map[string][]byte{"source.pdf": data}, manifest: manifest{Recipe: recipe{Version: 3}}, ocr: capture}
			if !tc.admitted {
				frozen.titles = []byte("code,version,citation,title\ninvented,1,A1,Title\n")
			}
			out := t.TempDir()
			err := parseStepWith(context.Background(), "", out, nil, table, frozen)
			if tc.fail {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, capture.gateCalls)
			if tc.admitted {
				require.Equal(t, 1, calls)
			} else {
				require.Zero(t, calls)
			}
			gaps := readRows[Gap](t, filepath.Join(out, "gaps.jsonl"))
			if tc.gap == "" {
				require.Empty(t, gaps)
			} else {
				require.Equal(t, []Gap{{Kind: tc.gap, Code: "invented", Version: "1", Count: 1}}, gaps)
				if tc.gap == "ocr_blocked" {
					class, blocks, classifyErr := classifyGap(gaps[0].Kind, version.Access)
					require.NoError(t, classifyErr)
					threshold := .5
					report := EvaluationReport{PreviousDiff: previousComparison{Status: "not_applicable", Pass: true}, CalibrationSHA256: "hash", Threshold: &threshold, EvaluationResult: EvaluationResult{Restored: true, RetrievalRecipeStatus: "measured", Invariant: InvariantResult{Pass: true}, Cohorts: map[string]CohortMetrics{"public": {Filter: FilterGate{Pass: true}}, "licensed": {Filter: FilterGate{Pass: true}}}}, Floors: map[string]FloorResult{"public": {Pass: true}, "licensed": {Pass: true}}}
					require.True(t, qualityPass(report))
					report.Gaps = []GapTotal{{Kind: gaps[0].Kind, Class: class, Blocks: blocks, Count: gaps[0].Count}}
					report.QualityPass = qualityPass(report)
					require.False(t, report.QualityPass)
				}
			}
			controls := readRows[Control](t, filepath.Join(out, "controls.jsonl"))
			if tc.admitted {
				require.Len(t, controls, 1)
			} else {
				require.Empty(t, controls)
				catalogs := readRows[catalog](t, filepath.Join(out, "catalogs.jsonl"))
				require.Len(t, catalogs, 1)
				reg := &registry.Registry{Frameworks: []registry.Framework{{Code: "alpha", Version: "1", Parser: "source"}, version}}
				parsed := map[string]*parse.Result{"alpha:1": {Nodes: []parse.Node{{Citation: "A"}}}, "invented:1": {Nodes: catalogs[0].Nodes}}
				input := []relate.Input{{From: relate.Key{Code: "alpha", Version: "1", Citation: "A"}, To: relate.Key{Code: "invented", Version: "1", Citation: "A1"}, Relation: "related", Source: "synthetic"}}
				edges, stats, relateErr := relate.Build(reg, parsed, input)
				require.NoError(t, relateErr)
				require.Len(t, edges, 1)
				require.False(t, edges[0].Resolved)
				require.Equal(t, 1, stats.Unresolved)
			}
		})
	}
}

func TestRunStepOCRParseUsesSealedWaivers(t *testing.T) {
	work := fixture(t)
	data, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	value := strings.Replace(string(pdfFixtureRegistry(data)), "iso27002-2022-pdf", "invented-pdf", 1)
	value = strings.Replace(value, "    parse_source: fw-alpha.json\n", "    parse_source: fw-alpha.json\n    ocr:\n      schema_version: 1\n      source: fw-alpha.json\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n", 1)
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(value), 0600))
	waiver := []byte("schema_version: 1\nwaivers: []\n")
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "trachuan", "ocr-waivers.yaml"), waiver, 0600))
	approvals := writeOCRApprovals(t, "approvals: []\n")
	source, _, err := prepare()
	require.NoError(t, err)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	table := inventedTable()
	entry := table["invented-pdf"]
	entry.Layout, entry.OCRPages = false, true
	original := entry.Parse
	entry.Parse = func(in parse.PDFInputs, sha string, expected *int) (*parse.Result, error) {
		require.Equal(t, []string{"page", ""}, in.Layout)
		return original(parse.PDFInputs{Layout: []string{"invented"}}, sha, expected)
	}
	table["invented-pdf"] = entry
	capture := &fakeCapture{gateDecisions: map[OCREditionKey]OCRGateDecision{{Code: "fw-alpha", Version: "v1"}: {Admitted: true, Pages: []string{"page", ""}}}}
	runtime := &fakePDFRuntime{}
	opts := RunOptions{ParserTable: table, OCRCapture: capture, PDFRuntime: runtime}
	request := DatabaseRequest{RunID: "invented", WorkDir: work}
	require.NoError(t, runStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
	require.NoError(t, runStep(context.Background(), base, "parse", request, source, &bytes.Buffer{}, nil, nil, opts))
	for _, step := range []string{"snapshot", "parse"} {
		raw, readErr := os.ReadFile(filepath.Join(base, step, "manifest.json"))
		require.NoError(t, readErr)
		var m struct {
			Recipe json.RawMessage `json:"recipe"`
		}
		require.NoError(t, json.Unmarshal(raw, &m))
		if step == "snapshot" {
			require.NoError(t, steprecipe.ValidateSnapshotRecipe(m.Recipe))
		} else {
			require.NoError(t, steprecipe.ValidateParseRecipeWithTable(m.Recipe, table))
		}
	}
	var m manifest
	raw, err := os.ReadFile(filepath.Join(base, "parse", "manifest.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &m))
	require.Equal(t, 7, m.Recipe.Version)
	require.EqualValues(t, 2, m.Recipe.Parameters["ocr_gate"])
	require.EqualValues(t, 1, m.Recipe.Parameters["ocr_waivers"])
	require.NotContains(t, m.Recipe.Parameters, "pdf_runtime_sha256")
	for _, value := range m.Recipe.Parameters["parsers"].([]any) {
		binding := value.(map[string]any)
		require.Equal(t, binding["id"] == "invented-pdf", binding["ocr_pages"])
		if binding["id"] == "invented-pdf" {
			require.Equal(t, false, binding["layout"])
			require.Equal(t, false, binding["bbox"])
		}
	}
	require.Equal(t, 1, capture.gateCalls)
	require.Equal(t, waiver, capture.gateWaivers)
	require.Equal(t, approvals, capture.gateApprovals)
	require.Equal(t, approvals, capture.request.Approvals)
	require.Equal(t, 2, capture.gateSelection)
	require.Zero(t, runtime.identityCalls)
	require.Zero(t, runtime.calls)
}

func TestParseOCRGateRejectsInvalidParserResults(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result *parse.Result
	}{
		{name: "invalid citation", result: &parse.Result{Nodes: []parse.Node{{Citation: "bad\n", CitationNorm: "BAD\n", Parent: -1}}}},
		{name: "invalid count", result: &parse.Result{Nodes: []parse.Node{}}},
		{name: "invalid lineage", result: &parse.Result{Nodes: []parse.Node{{Citation: "A", CitationNorm: "A", Parent: 0}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte("synthetic pdf")
			count := 1
			entry := parse.PDFParser{Revision: "1", SourceSHA: digest(data), Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { return tc.result, nil }}
			v := registry.Framework{Code: "invented", Version: "1", Access: "free", Parser: "invented", ParseSource: "source.pdf", ExpectedControls: &count, Files: []registry.File{{Path: "source.pdf", Role: "text", Format: "pdf", SHA256: digest(data), Size: int64(len(data))}}}
			frozen := &snapshotParseInputs{registry: &registry.Registry{Frameworks: []registry.Framework{v}}, sources: map[string][]byte{"source.pdf": data}, manifest: manifest{Recipe: recipe{Version: 3}}, ocr: &fakeCapture{gateDecisions: map[OCREditionKey]OCRGateDecision{{Code: "invented", Version: "1"}: {Admitted: true, Pages: []string{"text"}}}}}
			require.Error(t, parseStepWith(context.Background(), "", t.TempDir(), nil, parse.Table{"invented": entry}, frozen))
		})
	}
}

func TestBlockedOCRTitlesFailClosed(t *testing.T) {
	fixture(t)
	data, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	value := strings.Replace(string(pdfFixtureRegistry(data)), "iso27002-2022-pdf", "invented-pdf", 1)
	value = strings.Replace(value, "    parse_source: fw-alpha.json\n", "    parse_source: fw-alpha.json\n    ocr:\n      schema_version: 1\n      source: fw-alpha.json\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n", 1)
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(value), 0600))
	table := inventedOCRTable()
	titlePath := filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "trachuan", "titles.csv")
	original, err := os.ReadFile(titlePath)
	require.NoError(t, err)
	input := filepath.Join(t.TempDir(), "titles.csv")
	require.NoError(t, os.WriteFile(input, []byte("framework_code,version_label,citation_norm,title\nfw-alpha,v1,A-2,Title\n"), 0600))
	require.ErrorContains(t, CheckTitlesWithOptions(context.Background(), nil, table), "parse source")
	require.ErrorContains(t, ImportTitlesWithOptions(context.Background(), input, nil, table), "parse source")
	after, err := os.ReadFile(titlePath)
	require.NoError(t, err)
	require.Equal(t, original, after)
}

func TestBlockedOCRTitleValidation(t *testing.T) {
	data := []byte("synthetic pdf")
	count := 1
	entry := parse.PDFParser{Revision: "1", SourceSHA: digest(data), Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) {
		return nil, errors.New("unexpected parser")
	}}
	v := registry.Framework{Code: "invented", Version: "1", Access: "licensed", Parser: "invented", ParseSource: "source.pdf", ExpectedControls: &count, Files: []registry.File{{Path: "source.pdf", Role: "text", Format: "pdf", SHA256: digest(data), Size: int64(len(data))}}}
	for _, tc := range []struct {
		name, rows string
		valid      bool
	}{
		{name: "blocked citation deferred", rows: "invented,1,UNKNOWN,Title\n", valid: true},
		{name: "unknown edition", rows: "invented,2,UNKNOWN,Title\n"},
		{name: "blank title", rows: "invented,1,UNKNOWN, \n"},
		{name: "duplicate normalized citation", rows: "invented,1,A 1,Title\ninvented,1,A1,Title\n"},
		{name: "malformed csv", rows: "invented,1,\"unterminated\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frozen := &snapshotParseInputs{registry: &registry.Registry{Frameworks: []registry.Framework{v}}, sources: map[string][]byte{"source.pdf": data}, titles: []byte("code,version,citation,title\n" + tc.rows), manifest: manifest{Recipe: recipe{Version: 3}}, ocr: &fakeCapture{gateDecisions: map[OCREditionKey]OCRGateDecision{{Code: "invented", Version: "1"}: {}}}}
			err := parseStepWith(context.Background(), "", t.TempDir(), nil, parse.Table{"invented": entry}, frozen)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestParseFiveRejectsOCR(t *testing.T) {
	data := []byte("synthetic pdf")
	count := 1
	calls := 0
	entry := parse.PDFParser{Revision: "1", SourceSHA: digest(data), Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) { calls++; return nil, nil }}
	v := registry.Framework{Code: "invented", Version: "1", Access: "free", Parser: "invented", ParseSource: "source.pdf", ExpectedControls: &count, Files: []registry.File{{Path: "source.pdf", Role: "text", Format: "pdf", SHA256: digest(data), Size: int64(len(data))}}}
	capture := &fakeCapture{}
	frozen := &snapshotParseInputs{registry: &registry.Registry{Frameworks: []registry.Framework{v}}, sources: map[string][]byte{"source.pdf": data}, manifest: manifest{Recipe: recipe{Version: 2}}, ocr: capture}
	require.ErrorContains(t, parseStepWith(context.Background(), "", t.TempDir(), nil, parse.Table{"invented": entry}, frozen), "OCR parser unavailable")
	require.Zero(t, capture.gateCalls)
	require.Zero(t, calls)
}

func TestLocalTitlesOCRAdmission(t *testing.T) {
	termsData, err := os.ReadFile("../../../sources/frameworks.yaml")
	require.NoError(t, err)
	terms, _, found := strings.Cut(string(termsData), "ocr_caps:")
	require.True(t, found)
	terms = strings.Replace(terms, "review_until: '2027-02-28'", "review_until: '2099-02-28'", 1)
	fixture(t)
	data, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	value := strings.Replace(string(pdfFixtureRegistry(data)), "iso27002-2022-pdf", "invented-pdf", 1)
	value = strings.Replace(value, "    parse_source: fw-alpha.json\n", "    parse_source: fw-alpha.json\n    ocr:\n      schema_version: 1\n      source: fw-alpha.json\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n", 1)
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(terms+value), 0600))
	table := inventedTable()
	entry := table["invented-pdf"]
	entry.Layout, entry.OCRPages = false, true
	orig := entry.Parse
	entry.Parse = func(in parse.PDFInputs, sha string, expected *int) (*parse.Result, error) {
		require.Equal(t, []string{"synthetic"}, in.Layout)
		return orig(in, sha, expected)
	}
	table["invented-pdf"] = entry
	gate := func(context.Context, *registry.Registry) (map[OCREditionKey]OCRGateDecision, error) {
		return map[OCREditionKey]OCRGateDecision{{Code: "fw-alpha", Version: "v1"}: {Admitted: true, Pages: []string{"synthetic"}}}, nil
	}
	titlePath := filepath.Join(os.Getenv("FRAMEWORKS_SOURCE_DIR"), "trachuan", "titles.csv")
	require.NoError(t, os.WriteFile(titlePath, []byte("code,version,citation,title\nfw-alpha,v1,A,Family\nfw-alpha,v1,A-2,Title\nfw-alpha,v1,A-2(1),Child\n"), 0600))
	require.NoError(t, CheckTitlesWithLocalGate(context.Background(), nil, table, gate))
	input := filepath.Join(t.TempDir(), "titles.csv")
	require.NoError(t, os.WriteFile(input, []byte("framework_code,version_label,citation_norm,title\nfw-alpha,v1,A,Family\nfw-alpha,v1,A-2,Title\nfw-alpha,v1,A-2(1),Child\n"), 0600))
	require.NoError(t, ImportTitlesWithLocalGate(context.Background(), input, nil, table, gate))
	original, err := os.ReadFile(titlePath)
	require.NoError(t, err)
	blocked := func(context.Context, *registry.Registry) (map[OCREditionKey]OCRGateDecision, error) {
		return map[OCREditionKey]OCRGateDecision{}, nil
	}
	require.Error(t, CheckTitlesWithLocalGate(context.Background(), nil, table, blocked))
	require.Error(t, ImportTitlesWithLocalGate(context.Background(), input, nil, table, blocked))
	malformed := func(context.Context, *registry.Registry) (map[OCREditionKey]OCRGateDecision, error) {
		return nil, errors.New("parse OCR approvals: synthetic")
	}
	require.Error(t, CheckTitlesWithLocalGate(context.Background(), nil, table, malformed))
	require.Error(t, ImportTitlesWithLocalGate(context.Background(), input, nil, table, malformed))
	after, err := os.ReadFile(titlePath)
	require.NoError(t, err)
	require.Equal(t, original, after)
}
