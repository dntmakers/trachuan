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
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func inventedOCRTable() parse.Table {
	table := inventedTable()
	entry := table["invented-pdf"]
	entry.Layout = false
	entry.OCRPages = true
	entry.Parse = func(parse.PDFInputs, string, *int) (*parse.Result, error) {
		return nil, errors.New("parser must not run")
	}
	table["invented-pdf"] = entry
	return table
}

func TestOCRParserRecipeDoesNotRequirePDFRuntime(t *testing.T) {
	table := inventedOCRTable()
	binding, noRuntime, err := ParserRecipe("invented-pdf", table, "")
	require.NoError(t, err)
	require.Equal(t, false, binding["layout"])
	require.Equal(t, false, binding["bbox"])
	_, suppliedRuntime, err := ParserRecipe("invented-pdf", table, strings.Repeat("a", 64))
	require.NoError(t, err)
	require.Equal(t, noRuntime, suppliedRuntime)
	reg := &registry.Registry{Frameworks: []registry.Framework{{Parser: "invented-pdf"}}}
	parseRecipe, err := pdfParseRecipe(reg, "", table)
	require.NoError(t, err)
	require.NotContains(t, parseRecipe.Parameters, "pdf_runtime_sha256")
	parseRecipe, err = parseRecipeOCR(parseRecipe, table, 6)
	require.NoError(t, err)
	raw, err := json.Marshal(parseRecipe)
	require.NoError(t, err)
	require.NoError(t, steprecipe.ValidateParseRecipeWithTable(raw, table))
}

func TestSnapshotCapture_AlteredApprovedTerms(t *testing.T) {
	original, err := os.ReadFile("../../../sources/frameworks.yaml")
	require.NoError(t, err)
	terms, _, found := strings.Cut(string(original), "ocr_caps:")
	require.True(t, found)
	terms = strings.Replace(terms, "review_until: '2027-02-28'", "review_until: '2099-02-28'", 1)
	work := fixture(t)
	data, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(terms+string(data)), 0600))
	source, _, err := prepare()
	require.NoError(t, err)
	out := filepath.Join(work, "snapshot-terms")
	require.NoError(t, os.Mkdir(out, 0700))
	out, err = checkedDir(out)
	require.NoError(t, err)
	_, err = snapshotWithCapture(context.Background(), out, source, work, parse.Default(), newStagedOutputs(out), recipePair{3, 6}, &fakeCapture{}, nil)
	require.NoError(t, err)
}

func TestSnapshotCapture_UsesInjectedOCRParser(t *testing.T) {
	work := fixture(t)
	data, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	value := strings.Replace(string(pdfFixtureRegistry(data)), "iso27002-2022-pdf", "invented-pdf", 1)
	value = strings.Replace(value, "    parse_source: fw-alpha.json\n", "    parse_source: fw-alpha.json\n    ocr:\n      schema_version: 1\n      source: fw-alpha.json\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n", 1)
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(value), 0600))
	source, _, err := prepare()
	require.NoError(t, err)
	out := filepath.Join(work, "snapshot-test")
	require.NoError(t, os.Mkdir(out, 0700))
	out, err = checkedDir(out)
	require.NoError(t, err)
	capture := &fakeCapture{validateTable: true}
	_, err = snapshotWithCapture(context.Background(), out, source, work, inventedOCRTable(), newStagedOutputs(out), recipePair{3, 6}, capture, nil)
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(out, "ocr", "selection.jsonl"))
}

func TestOCRSealedRecipeReplayDoesNotInspectPDFRuntime(t *testing.T) {
	work := fixture(t)
	data, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	value := strings.Replace(string(pdfFixtureRegistry(data)), "iso27002-2022-pdf", "invented-pdf", 1)
	value = strings.Replace(value, "    parse_source: fw-alpha.json\n", "    parse_source: fw-alpha.json\n    ocr:\n      schema_version: 1\n      source: fw-alpha.json\n      vision_recipe: vision-ocr/builtin-latest/framework-ocr-vision-1\n      checker_recipe: claude-opus-5-5/high/framework-ocr-check-1\n      vision_terms: invented-vision\n      checker_terms: invented-checker\n", 1)
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", []byte(value), 0600))
	source, _, err := prepare()
	require.NoError(t, err)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	table := inventedOCRTable()
	runtime := &fakePDFRuntime{}
	capture := &fakeCapture{}
	opts := RunOptions{ParserTable: table, PDFRuntime: runtime, OCRCapture: capture, recipePair: recipePair{3, 6}}
	request := DatabaseRequest{RunID: "invented"}
	require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
	snapshotPath := filepath.Join(base, "snapshot", "manifest.json")
	raw, err := os.ReadFile(snapshotPath)
	require.NoError(t, err)
	var snapshot manifest
	require.NoError(t, json.Unmarshal(raw, &snapshot))
	snapshot.Recipe.Version = 3
	snapshot.Recipe.Parameters["ocr_selection"] = 1
	raw, err = json.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(snapshotPath, raw, 0600))
	frozen, err := readSnapshotParseInputs(base, table)
	require.NoError(t, err)
	parseRecipe, err := pdfParseRecipe(frozen.registry, "", table)
	require.NoError(t, err)
	parseRecipe, err = parseRecipeOCR(parseRecipe, table, 6)
	require.NoError(t, err)
	require.NotContains(t, parseRecipe.Parameters, "pdf_runtime_sha256")
	inputs, err := stepInputs(base, "parse", &frozen.manifestHash)
	require.NoError(t, err)
	tmp := filepath.Join(base, "parse-tmp")
	require.NoError(t, os.Mkdir(tmp, 0700))
	stage := newStagedOutputs(tmp)
	require.NoError(t, writeFile(tmp, "invented", []byte("invented"), stage))
	require.NoError(t, seal(tmp, filepath.Join(base, "parse"), parseRecipe, inputs, stage))
	var out bytes.Buffer
	require.NoError(t, testRunStep(context.Background(), base, "parse", request, source, &out, nil, nil, opts))
	require.Contains(t, out.String(), "parse skipped")
	require.Equal(t, 1, capture.verifyCalls)
	require.Zero(t, runtime.identityCalls)
	require.Zero(t, runtime.calls)
}
