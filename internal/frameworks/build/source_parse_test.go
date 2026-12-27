package build

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"github.com/stretchr/testify/require"
)

func TestParseSource_PDFRequiresExtractor(t *testing.T) {
	v := testPDFVersion("invented-pdf", []byte("invented"), 3)
	_, err := ParseSourceWithTable(context.Background(), v, []byte("invented"), nil, inventedTable())
	require.ErrorContains(t, err, "PDF extractor")
	var typedNil *recordingExtractor
	_, err = ParseSourceWithTable(context.Background(), v, []byte("invented"), typedNil, inventedTable())
	require.ErrorContains(t, err, "PDF extractor")
}

type recordingExtractor struct {
	calls int
	fail  bool
}

func (r *recordingExtractor) Extract(_ context.Context, data []byte, layout, bbox bool) (parse.PDFInputs, error) {
	r.calls++
	if r.fail {
		return parse.PDFInputs{}, errors.New("private detail")
	}
	if len(data) == 0 || !layout || bbox {
		return parse.PDFInputs{}, errors.New("unexpected extraction")
	}
	return parse.PDFInputs{Layout: []string{"invented"}}, nil
}

func TestParseSource_UsesExtractorAndHidesFailures(t *testing.T) {
	extractor := &recordingExtractor{}
	v := testPDFVersion("invented-pdf", []byte("invented"), 3)
	_, err := ParseSourceWithTable(context.Background(), v, []byte("invented"), extractor, inventedTable())
	require.NoError(t, err)
	require.Equal(t, 1, extractor.calls)
	extractor.fail = true
	_, err = ParseSourceWithTable(context.Background(), v, []byte("invented"), extractor, inventedTable())
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private detail")
}

func TestParseSource_CatalogDoesNotExtract(t *testing.T) {
	extractor := &recordingExtractor{fail: true}
	_, err := ParseSourceWithTable(context.Background(), registry.Framework{Parser: "nist-oscal-800-53"}, []byte("invented"), extractor, parse.Default())
	require.Error(t, err)
	require.Zero(t, extractor.calls)
}

func TestInjectedParserControlsRecipeAndExtraction(t *testing.T) {
	table := inventedTable()
	v := testPDFVersion("invented-pdf", []byte("invented"), 3)
	reg := &registry.Registry{Frameworks: []registry.Framework{v}}
	_, err := pdfParseRecipe(reg, "", table)
	require.ErrorContains(t, err, "PDF runtime identity")
	extractor := &recordingExtractor{}
	result, err := ParseSourceWithTable(context.Background(), v, []byte("invented"), extractor, table)
	require.NoError(t, err)
	require.Len(t, result.Nodes, 3)
	require.Equal(t, 1, extractor.calls)
}

func TestTitleCommandsUseInjectedPDFParser(t *testing.T) {
	fixture(t)
	data, err := os.ReadFile("sources/frameworks.yaml")
	require.NoError(t, err)
	data = []byte(strings.Replace(string(pdfFixtureRegistry(data)), "iso27002-2022-pdf", "invented-pdf", 1))
	require.NoError(t, os.WriteFile("sources/frameworks.yaml", data, 0600))
	extractor := &recordingExtractor{}
	input := filepath.Join(t.TempDir(), "input.csv")
	csv := "framework_code,version_label,citation_norm,title\nfw-alpha,v1,A,Family\nfw-alpha,v1,A-2,Control\nfw-alpha,v1,A-2(1),Child\n"
	require.NoError(t, os.WriteFile(input, []byte(csv), 0600))
	require.NoError(t, ImportTitlesWithOptions(context.Background(), input, extractor, inventedTable()))
	require.Equal(t, 1, extractor.calls)
	extractor.calls = 0
	require.NoError(t, CheckTitlesWithOptions(context.Background(), extractor, inventedTable()))
	require.Equal(t, 1, extractor.calls)
}

func TestParseSource_RejectsParserAbsentFromTable(t *testing.T) {
	data := []byte(`{"catalog":{"groups":[{"id":"a","title":"family","controls":[]}]}}`)
	count := 1
	v := registry.Framework{Parser: "nist-oscal-800-53", ExpectedControls: &count}
	_, err := ParseSourceWithTable(context.Background(), v, data, nil, parse.Table{})
	require.Error(t, err)
}

func TestParseSource_RejectsMissingOrWrongExpectedCount(t *testing.T) {
	table := inventedTable()
	for _, expected := range []*int{nil, new(int)} {
		v := testPDFVersion("invented-pdf", []byte("invented"), 3)
		v.ExpectedControls = expected
		_, err := ParseSourceWithTable(context.Background(), v, []byte("invented"), &recordingExtractor{}, table)
		require.Error(t, err)
	}
}

func TestParseSource_RejectsChangedSourceBeforeExtraction(t *testing.T) {
	data := []byte("invented")
	v := testPDFVersion("invented-pdf", data, 3)
	v.Files[0].SHA256 = strings.Repeat("0", 64)
	extractor := &recordingExtractor{}
	_, err := ParseSourceWithTable(context.Background(), v, data, extractor, inventedTable())
	require.Error(t, err)
	require.Zero(t, extractor.calls)
}

func testPDFVersion(name string, data []byte, count int) registry.Framework {
	return registry.Framework{Parser: name, ParseSource: "x.pdf", ExpectedControls: &count, Files: []registry.File{{Path: "x.pdf", Role: "text", Format: "pdf", Size: int64(len(data)), SHA256: digest(data)}}}
}

func TestParseSource_RejectsTamperedCatalog(t *testing.T) {
	data := []byte(`{"catalog":{"groups":[{"id":"a","title":"family","controls":[]}]}}`)
	count := 1
	v := registry.Framework{Parser: "nist-oscal-800-53", ExpectedControls: &count, Files: []registry.File{{Path: "x.json", Role: "catalog", Format: "json", Size: int64(len(data)), SHA256: strings.Repeat("0", 64)}}}
	_, err := ParseSourceWithTable(context.Background(), v, data, nil, parse.Default())
	require.ErrorContains(t, err, "source integrity")
}

func TestParseSource_CallbackCannotChangeExpectedCount(t *testing.T) {
	data := []byte("invented")
	v := testPDFVersion("invented-pdf", data, 2)
	table := inventedTable()
	entry := table["invented-pdf"]
	entry.Parse = func(_ parse.PDFInputs, _ string, expected *int) (*parse.Result, error) {
		*expected = 3
		return &parse.Result{Nodes: []parse.Node{{}, {}, {}}}, nil
	}
	table["invented-pdf"] = entry
	_, err := ParseSourceWithTable(context.Background(), v, data, &recordingExtractor{}, table)
	require.Error(t, err)
	require.Equal(t, 2, *v.ExpectedControls)
}

type mutatingExtractor struct{ table parse.Table }

func (m *mutatingExtractor) Extract(_ context.Context, _ []byte, _, _ bool) (parse.PDFInputs, error) {
	entry := m.table["invented-pdf"]
	entry.Parse = func(parse.PDFInputs, string, *int) (*parse.Result, error) { return nil, errors.New("changed parser") }
	m.table["invented-pdf"] = entry
	return parse.PDFInputs{Layout: []string{"invented"}}, nil
}

func TestParseSource_FreezesParserDuringExtraction(t *testing.T) {
	table := inventedTable()
	v := testPDFVersion("invented-pdf", []byte("invented"), 3)
	result, err := ParseSourceWithTable(context.Background(), v, []byte("invented"), &mutatingExtractor{table}, table)
	require.NoError(t, err)
	require.Len(t, result.Nodes, 3)
}

func TestLazyPDFRuntime_CancelledSetup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runtime := NewLazyPDFRuntime(ctx)
	_, err := runtime.Extract(ctx, []byte("invented"), true, false)
	require.ErrorIs(t, err, context.Canceled)
}

type replacementExtractor struct{ ordinary, replacement int }

func (e *replacementExtractor) Extract(context.Context, []byte, bool, bool) (parse.PDFInputs, error) {
	e.ordinary++
	return parse.PDFInputs{}, nil
}
func (e *replacementExtractor) ExtractWithReplacement(_ context.Context, _ []byte, _, _ bool, r rune) (parse.PDFInputs, error) {
	e.replacement++
	return parse.PDFInputs{Replacements: int(r)}, nil
}

func TestParseSource_ReplacementRequiresDeclarationAndFingerprint(t *testing.T) {
	data := []byte("invented")
	v := testPDFVersion("invented-pdf", data, 1)
	table := inventedTable()
	p := table["invented-pdf"]
	p.Layout, p.BBox = true, true
	p.Parse = func(in parse.PDFInputs, _ string, _ *int) (*parse.Result, error) {
		return &parse.Result{Nodes: []parse.Node{{Ordinal: in.Replacements}}}, nil
	}
	table["invented-pdf"] = p
	e := &replacementExtractor{}
	_, err := ParseSourceWithTable(context.Background(), v, data, e, table)
	require.NoError(t, err)
	require.Equal(t, 1, e.ordinary)
	require.Zero(t, e.replacement)
	p.Replacement, p.SourceSHA, p.ReplacementCount = '\a', digest(data), 7
	table["invented-pdf"] = p
	result, err := ParseSourceWithTable(context.Background(), v, data, e, table)
	require.NoError(t, err)
	require.Equal(t, 7, result.Nodes[0].Ordinal)
	require.Equal(t, 1, e.replacement)
	p.SourceSHA = strings.Repeat("a", 64)
	table["invented-pdf"] = p
	_, err = ParseSourceWithTable(context.Background(), v, data, e, table)
	require.Error(t, err)
	require.Equal(t, 1, e.replacement)
}

func TestPDFRecipe_BindsReplacement(t *testing.T) {
	data := []byte("invented")
	v := testPDFVersion("invented-pdf", data, 1)
	reg := &registry.Registry{Frameworks: []registry.Framework{v}}
	table := inventedTable()
	p := table["invented-pdf"]
	p.BBox = true
	table["invented-pdf"] = p
	a, err := pdfParseRecipe(reg, strings.Repeat("a", 64), table)
	require.NoError(t, err)
	p.Replacement, p.SourceSHA, p.ReplacementCount = '\a', digest(data), 7
	table["invented-pdf"] = p
	b, err := pdfParseRecipe(reg, strings.Repeat("a", 64), table)
	require.NoError(t, err)
	require.NotEqual(t, a.Parameters["parsers"], b.Parameters["parsers"])
}

func TestParserRecipe_BindingMatchesParseRecipe(t *testing.T) {
	table := inventedTable()
	binding, hash, err := ParserRecipe("invented-pdf", table, strings.Repeat("a", 64))
	require.NoError(t, err)
	require.Len(t, hash, 64)
	v := testPDFVersion("invented-pdf", []byte("invented"), 1)
	r, err := pdfParseRecipe(&registry.Registry{Frameworks: []registry.Framework{v}}, strings.Repeat("a", 64), table)
	require.NoError(t, err)
	require.Equal(t, binding, r.Parameters["parsers"].([]map[string]any)[0])
	p := table["invented-pdf"]
	p.BBox, p.Replacement, p.SourceSHA, p.ReplacementCount = true, '\a', digest([]byte("invented")), 7
	table["invented-pdf"] = p
	_, changed, err := ParserRecipe("invented-pdf", table, strings.Repeat("a", 64))
	require.NoError(t, err)
	require.NotEqual(t, hash, changed)
}

func TestParseSource_RejectsWrongPinnedPDFBeforeExtraction(t *testing.T) {
	data := []byte("invented amendment")
	v := testPDFVersion("iso27001-2022-pdf", data, 1)
	extractor := &recordingExtractor{}
	_, err := ParseSourceWithTable(context.Background(), v, data, extractor, parse.Default())
	require.Error(t, err)
	require.Zero(t, extractor.calls)
}

func TestParserRecipe_RevisionCannotAliasReplacement(t *testing.T) {
	table := inventedTable()
	p := table["invented-pdf"]
	p.BBox, p.Replacement, p.SourceSHA, p.ReplacementCount = true, '\a', digest([]byte("invented")), 7
	table["invented-pdf"] = p
	a, _, err := ParserRecipe("invented-pdf", table, strings.Repeat("a", 64))
	require.NoError(t, err)
	p.Revision = a["revision"].(string)
	p.Replacement, p.ReplacementCount = 0, 0
	table["invented-pdf"] = p
	b, _, err := ParserRecipe("invented-pdf", table, strings.Repeat("a", 64))
	require.NoError(t, err)
	require.NotEqual(t, a, b)
}

func TestParserRecipe_BindsRuntimeAndReplacementCount(t *testing.T) {
	table := inventedTable()
	p := table["invented-pdf"]
	p.BBox, p.Replacement, p.ReplacementCount = true, '\a', 7
	table["invented-pdf"] = p
	a, hashA, err := ParserRecipe("invented-pdf", table, strings.Repeat("a", 64))
	require.NoError(t, err)
	b, hashB, err := ParserRecipe("invented-pdf", table, strings.Repeat("b", 64))
	require.NoError(t, err)
	require.Equal(t, a, b)
	require.NotEqual(t, hashA, hashB)
	p.ReplacementCount++
	table["invented-pdf"] = p
	_, hashC, err := ParserRecipe("invented-pdf", table, strings.Repeat("a", 64))
	require.NoError(t, err)
	require.NotEqual(t, hashA, hashC)
}

func TestParserRecipe_AmendmentPinsChangeRecipeAndRejectResume(t *testing.T) {
	table := inventedTable()
	entry := table["invented-pdf"]
	entry.EditionCode, entry.EditionVersion = "alpha", "2"
	entry.AmendsCode, entry.AmendsVersion = "alpha", "1"
	table["invented-pdf"] = entry
	reg := &registry.Registry{Frameworks: []registry.Framework{{Code: "alpha", Version: "2", Parser: "invented-pdf"}}}
	identity := strings.Repeat("a", 64)
	old, err := pdfParseRecipe(reg, identity, table)
	require.NoError(t, err)
	_, oldHash, err := ParserRecipe("invented-pdf", table, identity)
	require.NoError(t, err)
	work := t.TempDir()
	tmp, target := filepath.Join(work, "tmp"), filepath.Join(work, "parse")
	require.NoError(t, os.Mkdir(tmp, 0700))
	stage := newStagedOutputs(tmp)
	require.NoError(t, writeFile(tmp, "artifact", []byte("invented"), stage))
	inputs := map[string]*string{}
	require.NoError(t, seal(tmp, target, old, inputs, stage))
	for _, edit := range []func(*parse.PDFParser){func(p *parse.PDFParser) { p.EditionCode = "beta" }, func(p *parse.PDFParser) { p.EditionVersion = "3" }, func(p *parse.PDFParser) { p.AmendsCode = "beta" }, func(p *parse.PDFParser) { p.AmendsVersion = "3" }} {
		changed := entry
		edit(&changed)
		table["invented-pdf"] = changed
		_, hash, err := ParserRecipe("invented-pdf", table, identity)
		require.NoError(t, err)
		require.NotEqual(t, oldHash, hash)
		next, err := pdfParseRecipe(reg, identity, table)
		require.NoError(t, err)
		require.ErrorContains(t, (&runState{parserTable: table}).validateStep(work, "parse", next, inputs), "inputs or recipe changed")
	}
}
