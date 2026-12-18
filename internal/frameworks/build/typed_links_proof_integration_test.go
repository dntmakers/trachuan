//go:build integration

package build

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/knowledge"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

type restoredMappingSnapshot struct {
	ID                            int
	Kind                          string
	FromCode, FromVer, FromCit    string
	ToCode, ToVer, ToCit          *string
	LawCountry, LawKey, LawAnchor *string
	Relation, Source              string
	FromVersionID, ToVersionID    *int64
	Resolved                      bool
}

type restoredGapSnapshot struct {
	Kind, Class, Code, Version, Subject, Detail string
	Blocks                                      bool
}

type restoredReleaseCounts struct {
	Frameworks int
	Versions   int
	Controls   int
	Sealed     bool
}

type perturbationRunSnapshot struct {
	relateEdges            []byte
	relateGaps             []byte
	knowledgeReport        []byte
	buildIdentity          []byte
	buildChanges           []byte
	evalIdentity           []byte
	evalChanges            []byte
	restoredEdges          RestoredEdgesResult
	downstreamCheck        DownstreamCheckResult
	releaseCounts          restoredReleaseCounts
	restoredMappings       []restoredMappingSnapshot
	publicQualityGaps      []restoredGapSnapshot
	publicGapTotals        []GapTotal
	licensedOriginalTitles map[string]string
	publicControlTitles    map[string]string
	publicTextSurface      []string
}

func queryRestoredMappings(ctx context.Context, conn *pgx.Conn) ([]restoredMappingSnapshot, error) {
	rows, err := conn.Query(ctx, `SELECT id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,to_version_id,resolved FROM control_mapping ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []restoredMappingSnapshot
	for rows.Next() {
		var r restoredMappingSnapshot
		if err = rows.Scan(&r.ID, &r.Kind, &r.FromCode, &r.FromVer, &r.FromCit, &r.ToCode, &r.ToVer, &r.ToCit, &r.LawCountry, &r.LawKey, &r.LawAnchor, &r.Relation, &r.Source, &r.FromVersionID, &r.ToVersionID, &r.Resolved); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func queryRestoredPublicGaps(ctx context.Context, conn *pgx.Conn) ([]restoredGapSnapshot, error) {
	rows, err := conn.Query(ctx, `SELECT q.kind,q.class,v.framework_code,v.version,q.subject,q.detail,q.blocks FROM quality_gap q JOIN framework_version v ON v.id=q.version_id WHERE q.class='public' ORDER BY q.kind,v.framework_code,v.version,q.subject,q.detail`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []restoredGapSnapshot
	for rows.Next() {
		var r restoredGapSnapshot
		if err = rows.Scan(&r.Kind, &r.Class, &r.Code, &r.Version, &r.Subject, &r.Detail, &r.Blocks); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func queryRestoredReleaseCounts(ctx context.Context, conn *pgx.Conn) (restoredReleaseCounts, error) {
	var out restoredReleaseCounts
	err := conn.QueryRow(ctx, `SELECT framework_count,version_count,control_count,versions_sealed FROM release`).Scan(&out.Frameworks, &out.Versions, &out.Controls, &out.Sealed)
	return out, err
}

func queryLicensedOriginalTitles(ctx context.Context, conn *pgx.Conn) (map[string]string, error) {
	rows, err := conn.Query(ctx, `SELECT v.framework_code || ':' || v.version || '#' || c.citation, t.title_original FROM control_text t JOIN control c ON c.id=t.control_id JOIN framework_version v ON v.id=c.version_id WHERE v.access='licensed' ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, title string
		if err = rows.Scan(&key, &title); err != nil {
			return nil, err
		}
		out[key] = title
	}
	return out, rows.Err()
}

func queryPublicControlTitles(ctx context.Context, conn *pgx.Conn) (map[string]string, error) {
	rows, err := conn.Query(ctx, `SELECT v.framework_code || ':' || v.version || '#' || c.citation, COALESCE(c.title, '') FROM control c JOIN framework_version v ON v.id=c.version_id ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, title string
		if err = rows.Scan(&key, &title); err != nil {
			return nil, err
		}
		out[key] = title
	}
	return out, rows.Err()
}

func queryPublicTextSurface(ctx context.Context, conn *pgx.Conn) ([]string, error) {
	queries := []string{
		`SELECT COALESCE(title, '') FROM control ORDER BY id`,
		`SELECT content FROM public_chunk ORDER BY id`,
		`SELECT token FROM public_posting ORDER BY version_id, token`,
		`SELECT subject || ' ' || detail FROM quality_gap WHERE class='public' ORDER BY kind, version_id, subject, detail`,
	}
	var values []string
	for _, q := range queries {
		rows, err := conn.Query(ctx, q)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var v string
			if err = rows.Scan(&v); err != nil {
				rows.Close()
				return nil, err
			}
			values = append(values, v)
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return values, nil
}

func runPerturbationBuild(t *testing.T, licensedTitle, reviewedEdges, knowledgeYAML string, lawTargets []lawinput.ProjectedTarget) perturbationRunSnapshot {
	t.Helper()
	env := setupTypedRelateEnv(t, typedRelateConfig{
		licensedTitle:                licensedTitle,
		extraUntitledLicensedControl: true,
		reviewedEdges:                reviewedEdges,
		knowledgeYAML:                knowledgeYAML,
		lawTargets:                   lawTargets,
	})
	env.opts.projectDownstream = nil
	env.opts.inspectRestored = nil

	pred := stagePredecessor(t, env.source, env.work, "20990101")
	predManifest := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
	env.opts.verifyPredecessor = fakePredecessorVerifier(t, pred.rel, predManifest, nil, nil, nil)

	var snap perturbationRunSnapshot
	ctx := context.Background()
	buildConn := frameworkDB(t)
	db := restoredEvalDatabase{
		t:       t,
		buildDB: buildConn,
		tamper: func(ctx context.Context, restored *pgx.Conn) error {
			var err error
			if snap.releaseCounts, err = queryRestoredReleaseCounts(ctx, restored); err != nil {
				return err
			}
			if snap.restoredMappings, err = queryRestoredMappings(ctx, restored); err != nil {
				return err
			}
			if snap.publicQualityGaps, err = queryRestoredPublicGaps(ctx, restored); err != nil {
				return err
			}
			allTotals, err := ReadEvaluationGaps(ctx, restored)
			if err != nil {
				return err
			}
			for _, total := range allTotals {
				if total.Class == "public" {
					snap.publicGapTotals = append(snap.publicGapTotals, total)
				}
			}
			if snap.licensedOriginalTitles, err = queryLicensedOriginalTitles(ctx, restored); err != nil {
				return err
			}
			if snap.publicControlTitles, err = queryPublicControlTitles(ctx, restored); err != nil {
				return err
			}
			snap.publicTextSurface, err = queryPublicTextSurface(ctx, restored)
			return err
		},
	}

	base := filepath.Join(env.work, "20990102")
	request := DatabaseRequest{WorkDir: env.work, Rel: "20990102", RunID: "perturb"}
	require.NoError(t, os.MkdirAll(base, 0700))
	opts := env.opts
	opts.state = &runState{}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"} {
		require.NoError(t, testRunStep(ctx, base, step, request, env.source, &bytes.Buffer{}, fakeEmbedder{}, db, opts), step)
	}

	var err error
	snap.relateEdges, err = os.ReadFile(filepath.Join(base, "relate", "edges.jsonl"))
	require.NoError(t, err)
	snap.relateGaps, err = os.ReadFile(filepath.Join(base, "relate", "gaps.jsonl"))
	require.NoError(t, err)
	snap.knowledgeReport, err = os.ReadFile(filepath.Join(base, "relate", "knowledge-report.json"))
	require.NoError(t, err)
	snap.buildIdentity, err = os.ReadFile(filepath.Join(base, "build", "identity.jsonl"))
	require.NoError(t, err)
	snap.buildChanges, err = os.ReadFile(filepath.Join(base, "build", "changes.jsonl"))
	require.NoError(t, err)
	snap.evalIdentity, err = os.ReadFile(filepath.Join(base, "evaluate", "identity.jsonl"))
	require.NoError(t, err)
	snap.evalChanges, err = os.ReadFile(filepath.Join(base, "evaluate", "changes.jsonl"))
	require.NoError(t, err)

	reports := readRows[EvaluationReport](t, filepath.Join(base, "evaluate", "report.json"))
	require.Len(t, reports, 1)
	snap.restoredEdges = reports[0].RestoredEdges
	snap.downstreamCheck = reports[0].Downstream
	return snap
}

func TestTypedLinksProof_LicensedTitlePerturbationThroughRestoreAndExport(t *testing.T) {
	parent := "CIS"
	cisSHA := syntheticControlHash(t, "ciscontrols", "v8.1", "CIS-1", "control", &parent, []string{"CIS"}, 2, "Our CIS 1 title")
	lawQuote := "synthetic verified Vietnamese law quote"
	appliedTarget := defaultLawTarget("vn:vbpl:1", "dieu-5", "Prefix "+lawQuote+" suffix.")
	staleTarget := defaultLawTarget("vn:vbpl:2", "dieu-1", "Prefix stale quote suffix.")
	staleTarget.Document.BaselineServed = true

	reviewed := `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n"
	knowledgeYAML := syntheticKnowledgeEntryYAML("law-link-1", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", lawQuote, cisSHA, appliedTarget) +
		syntheticKnowledgeEntryYAML("law-link-stale", "vn:vbpl:2", "dieu-1", "ciscontrols", "v8.1", "CIS-1", "stale quote", cisSHA, staleTarget)
	lawTargets := []lawinput.ProjectedTarget{appliedTarget, staleTarget}

	titleA := "Original licensed publisher title perturbalpha"
	titleB := "Perturbed completely different publisher title perturbomega"

	runA := runPerturbationBuild(t, titleA, reviewed, knowledgeYAML, lawTargets)
	runB := runPerturbationBuild(t, titleB, reviewed, knowledgeYAML, lawTargets)

	require.Equal(t, titleA, runA.licensedOriginalTitles["ciscontrols:v8.1#CIS-1"])
	require.Equal(t, titleB, runB.licensedOriginalTitles["ciscontrols:v8.1#CIS-1"])
	require.Equal(t, titleA, runA.licensedOriginalTitles["iso27001:2022#A.5.2"])
	require.Equal(t, titleB, runB.licensedOriginalTitles["iso27001:2022#A.5.2"])
	require.Equal(t, titleA, runA.licensedOriginalTitles["iso27001:2022#A.5.3"])
	require.Equal(t, titleB, runB.licensedOriginalTitles["iso27001:2022#A.5.3"])
	require.NotEqual(t, runA.licensedOriginalTitles, runB.licensedOriginalTitles)

	require.Equal(t, restoredReleaseCounts{Frameworks: 3, Versions: 3, Controls: 8, Sealed: true}, runA.releaseCounts)
	require.Equal(t, runA.releaseCounts, runB.releaseCounts)

	require.Equal(t, runA.relateEdges, runB.relateEdges)
	require.Equal(t, runA.relateGaps, runB.relateGaps)

	var gotReportA []knowledge.Record
	require.NoError(t, json.Unmarshal(runA.knowledgeReport, &gotReportA))
	require.Equal(t, []knowledge.Record{
		{ID: "law-link-1", Kind: "control_law_link", TargetKey: "vn:vbpl:1", Outcome: knowledge.OutcomeApplied},
		{ID: "law-link-stale", Kind: "control_law_link", TargetKey: "vn:vbpl:2", Outcome: knowledge.OutcomeStale, Reason: "2"},
	}, gotReportA)
	require.Equal(t, runA.knowledgeReport, runB.knowledgeReport)

	require.Equal(t, runA.restoredMappings, runB.restoredMappings)
	require.Len(t, runA.restoredMappings, 5)
	require.Equal(t, []restoredGapSnapshot{
		{Kind: "knowledge_stale", Class: "public", Code: "ciscontrols", Version: "v8.1", Subject: "law-link-stale", Detail: "1:2", Blocks: false},
		{Kind: "mapping_dropped", Class: "public", Code: "nist80053", Version: "r5", Subject: "fw:nist80053:r5", Detail: "1", Blocks: false},
		{Kind: "mapping_unresolved", Class: "public", Code: "nist80053", Version: "r5", Subject: "AC-1", Detail: "1", Blocks: false},
		{Kind: "title_missing", Class: "public", Code: "iso27001", Version: "2022", Subject: "A.5.3", Detail: "1", Blocks: true},
	}, runA.publicQualityGaps)
	require.Equal(t, runA.publicQualityGaps, runB.publicQualityGaps)
	require.Equal(t, []GapTotal{
		{Kind: "knowledge_stale", Class: "public", Blocks: false, Count: 1},
		{Kind: "mapping_dropped", Class: "public", Blocks: false, Count: 1},
		{Kind: "mapping_unresolved", Class: "public", Blocks: false, Count: 1},
		{Kind: "title_missing", Class: "public", Blocks: true, Count: 1},
	}, runA.publicGapTotals)
	require.Equal(t, runA.publicGapTotals, runB.publicGapTotals)

	require.Equal(t, RestoredEdgesResult{EdgeCount: 5, EvidenceCount: 2, LawBasisCount: 1, Pass: true}, runA.restoredEdges)
	require.Equal(t, runA.restoredEdges, runB.restoredEdges)
	require.True(t, runA.downstreamCheck.Pass)
	require.Equal(t, runA.downstreamCheck, runB.downstreamCheck)

	require.Equal(t, "", runA.publicControlTitles["iso27001:2022#A.5.3"])
	require.Equal(t, "", runB.publicControlTitles["iso27001:2022#A.5.3"])
	require.Equal(t, runA.publicControlTitles, runB.publicControlTitles)

	for _, leaked := range []string{titleA, titleB, "perturbalpha", "perturbomega"} {
		for _, v := range runA.publicTextSurface {
			require.NotContains(t, strings.ToLower(v), strings.ToLower(leaked))
		}
		for _, v := range runB.publicTextSurface {
			require.NotContains(t, strings.ToLower(v), strings.ToLower(leaked))
		}
		require.NotContains(t, strings.ToLower(string(runA.evalIdentity)), strings.ToLower(leaked))
		require.NotContains(t, strings.ToLower(string(runB.evalIdentity)), strings.ToLower(leaked))
		require.NotContains(t, strings.ToLower(string(runA.evalChanges)), strings.ToLower(leaked))
		require.NotContains(t, strings.ToLower(string(runB.evalChanges)), strings.ToLower(leaked))
	}

	changesA, err := downstream.ReadChanges(bytes.NewReader(runA.evalChanges))
	require.NoError(t, err)
	require.False(t, changesA.Header.Baseline)
	require.NotNil(t, changesA.Header.Previous)
	require.Equal(t, "20990101", changesA.Header.Previous.Rel)
	require.NotEmpty(t, changesA.Records)
	changeKinds := map[string]int{}
	for _, rec := range changesA.Records {
		changeKinds[rec.Kind]++
	}
	require.Equal(t, 3, changeKinds[downstream.ChangeVersionAdded])
	require.Equal(t, 8, changeKinds[downstream.ChangeControlAdded])
	require.Equal(t, 5, changeKinds[downstream.ChangeEdgeAdded])

	require.Equal(t, runA.buildIdentity, runB.buildIdentity)
	require.Equal(t, runA.evalIdentity, runB.evalIdentity)
	require.Equal(t, runA.buildIdentity, runA.evalIdentity)
	require.Equal(t, runA.buildChanges, runB.buildChanges)
	require.Equal(t, runA.evalChanges, runB.evalChanges)
	require.Equal(t, runA.buildChanges, runA.evalChanges)

	identity, err := downstream.ReadIdentity(bytes.NewReader(runA.evalIdentity))
	require.NoError(t, err)
	require.Len(t, identity.Edges, 5)
	kinds := map[string]int{}
	for _, edge := range identity.Edges {
		kinds[edge.EdgeKind]++
	}
	require.Equal(t, map[string]int{
		downstream.EdgeWithinVersion: 2,
		downstream.EdgeCrossVersion:  2,
		downstream.EdgeControlLaw:    1,
	}, kinds)
}

func makeCSFWorkbookBytes(t *testing.T, rows [][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, f.Close()) })
	require.NoError(t, f.SetSheetName("Sheet1", "CSF 2.0"))
	for i, row := range rows {
		for j, value := range row {
			cell, err := excelize.CoordinatesToCellName(j+1, i+1)
			require.NoError(t, err)
			require.NoError(t, f.SetCellStr("CSF 2.0", cell, value))
		}
	}
	buf, err := f.WriteToBuffer()
	require.NoError(t, err)
	return buf.Bytes()
}

func setupCSFFixtureEnv(t *testing.T, describedFirst bool) typedRelateEnv {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	home := filepath.Join(root, "home")
	require.NoError(t, os.Mkdir(home, 0700))
	t.Setenv("HOME", home)
	source := filepath.Join(root, "source")
	work := filepath.Join(root, "work")
	require.NoError(t, os.MkdirAll(filepath.Join(source, "trachuan"), 0700))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "sources"), 0700))
	t.Setenv("FRAMEWORKS_SOURCE_DIR", source)
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	t.Setenv("TMPDIR", root)

	bare := []string{"EXAMPLE (XX)", "", "", "", "Other: bare"}
	described := []string{"EXAMPLE (XX): invented detail", "", "", "", "Other: described"}
	first, second := bare, described
	if describedFirst {
		first, second = described, bare
	}
	csfRows := [][]string{
		{},
		{},
		first,
		second,
		{"", "invented (XX.YY): [Withdrawn: Moved to XX.ZZ, invented narrative]"},
		{"", "", "XX.YY-01: invented", "", "ISO/IEC 27001: 2022: Annex A Controls: 9.9\nISO/IEC 27001: 2022: Control 9.8,\nISO/IEC 27001: 2022: Annex A Controls: None\nISO/IEC 27001: 2022: Mandatory Clause: N/A\nISO/IEC 27001: 2022: unknown value\nISO/IEC 27001: 2022: Annex A Controls:\nISO/IEC 27001:\nISO/IEC 27001"},
	}
	csfData := makeCSFWorkbookBytes(t, csfRows)
	otherData := []byte(`{"catalog":{"groups":[{"id":"oth","title":"Other Group","controls":[{"id":"oth-1","props":[{"name":"label","value":"described"}],"title":"Described Control","parts":[{"prose":"Described body"}]},{"id":"oth-2","props":[{"name":"label","value":"bare"}],"title":"Bare Control","parts":[{"prose":"Bare body"}]}]}]}}`)
	isoData := []byte(`{"catalog":{"groups":[{"id":"a","title":"ISO Group","controls":[{"id":"a-9-8","props":[{"name":"label","value":"A.9.8"}],"title":"ISO A.9.8 publisher title","parts":[{"prose":"ISO A.9.8 body"}]},{"id":"a-9-9","props":[{"name":"label","value":"A.9.9"}],"title":"ISO A.9.9 publisher title","parts":[{"prose":"ISO A.9.9 body"}]}]}]}}`)

	require.NoError(t, os.WriteFile(filepath.Join(source, "csf.xlsx"), csfData, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "other.json"), otherData, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "iso.json"), isoData, 0600))

	//nolint:misspell // Registry field names follow the schema.
	regYAML := fmt.Sprintf(`frameworks:
  - code: fw-csf
    version: '2.0'
    name: Synthetic CSF
    publisher: Synthetic
    language: en
    access: free
    licence_kind: public-domain
    licence_url: https://example.invalid/csf
    ordinal: 1
    citation_scheme: nist-csf-2
    parser: nist-csf-2-xlsx
    expected_controls: 3
    files:
      - path: csf.xlsx
        sha256: %x
        size: %d
        role: catalog
        format: xlsx
  - code: fw-other
    version: '1'
    name: Synthetic Other
    publisher: Synthetic
    language: en
    access: free
    licence_kind: public-domain
    licence_url: https://example.invalid/other
    ordinal: 1
    citation_scheme: synthetic-other
    aliases:
      - Other
    parser: nist-oscal-800-53
    expected_controls: 3
    files:
      - path: other.json
        sha256: %x
        size: %d
        role: catalog
        format: oscal-json
  - code: iso27001
    version: '2022'
    name: Synthetic ISO 27001
    publisher: Synthetic
    language: en
    access: licensed
    licence_kind: proprietary
    licence_url: https://example.invalid/iso
    ordinal: 1
    citation_scheme: iso-ams
    aliases:
      - ISO/IEC 27001
    parser: nist-oscal-800-53
    expected_controls: 3
    files:
      - path: iso.json
        sha256: %x
        size: %d
        role: catalog
        format: oscal-json
`, sha256.Sum256(csfData), len(csfData),
		sha256.Sum256(otherData), len(otherData),
		sha256.Sum256(isoData), len(isoData))

	require.NoError(t, os.WriteFile(filepath.Join(root, "sources/frameworks.yaml"), []byte(regYAML), 0600))
	titlesCSV := strings.Join([]string{
		"code,version,citation,title",
		"iso27001,2022,A,Our ISO group",
		"iso27001,2022,A.9.8,Our ISO A.9.8 title",
		"iso27001,2022,A.9.9,Our ISO A.9.9 title",
	}, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan/titles.csv"), []byte(titlesCSV), 0600))

	require.NoError(t, os.MkdirAll(work, 0700))
	realSource, err := filepath.EvalSymlinks(source)
	require.NoError(t, err)
	realWork, err := filepath.EvalSymlinks(work)
	require.NoError(t, err)
	return typedRelateEnv{
		root:   root,
		source: realSource,
		work:   realWork,
		base:   filepath.Join(realWork, "20990101"),
		opts:   RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}},
	}
}

func TestTypedLinksProof_CSFFixturesThroughRestoreAndReducedExport(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	var prevEdgesBytes []byte
	var prevIdentityBytes []byte

	for _, tc := range []struct {
		name           string
		describedFirst bool
	}{
		{name: "bare first", describedFirst: false},
		{name: "described first", describedFirst: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := setupCSFFixtureEnv(t, tc.describedFirst)
			ctx := context.Background()
			buildConn := frameworkDB(t)
			var restoredMappings []restoredMappingSnapshot
			var restoredPublicGaps []restoredGapSnapshot
			var totalGapRows int
			db := restoredEvalDatabase{
				t:       t,
				buildDB: buildConn,
				tamper: func(ctx context.Context, restored *pgx.Conn) error {
					var err error
					if restoredMappings, err = queryRestoredMappings(ctx, restored); err != nil {
						return err
					}
					if restoredPublicGaps, err = queryRestoredPublicGaps(ctx, restored); err != nil {
						return err
					}
					return restored.QueryRow(ctx, `SELECT count(*) FROM quality_gap`).Scan(&totalGapRows)
				},
			}

			request := DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "csf-proof"}
			require.NoError(t, os.MkdirAll(env.base, 0700))
			opts := env.opts
			opts.state = &runState{}
			for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build", "evaluate"} {
				require.NoError(t, testRunStep(ctx, env.base, step, request, env.source, &bytes.Buffer{}, fakeEmbedder{}, db, opts), step)
			}

			edgesBytes, err := os.ReadFile(filepath.Join(env.base, "relate", "edges.jsonl"))
			require.NoError(t, err)
			wantEdges := strings.Join([]string{
				`{"kind":"cross_version","from":{"code":"fw-csf","version":"2.0","citation":"XX"},"to":{"code":"fw-other","version":"1","citation":"described"},"relation":"related","source":"nist-csf-references","resolved":true,"admission":"direct"}`,
				`{"kind":"within_version","from":{"code":"fw-csf","version":"2.0","citation":"XX.YY"},"to":{"code":"fw-csf","version":"2.0","citation":"XX.ZZ"},"relation":"moved-to","source":"nist-csf-withdrawals","resolved":false,"admission":"direct"}`,
				`{"kind":"cross_version","from":{"code":"fw-csf","version":"2.0","citation":"XX.YY-01"},"to":{"code":"iso27001","version":"2022","citation":"A.9.8"},"relation":"related","source":"nist-csf-references","resolved":true,"admission":"direct"}`,
				`{"kind":"cross_version","from":{"code":"fw-csf","version":"2.0","citation":"XX.YY-01"},"to":{"code":"iso27001","version":"2022","citation":"A.9.9"},"relation":"related","source":"nist-csf-references","resolved":true,"admission":"direct"}`,
			}, "\n") + "\n"
			require.Equal(t, wantEdges, string(edgesBytes))
			require.NotContains(t, string(edgesBytes), `"bare"`)

			gapsBytes, err := os.ReadFile(filepath.Join(env.base, "relate", "gaps.jsonl"))
			require.NoError(t, err)
			require.Equal(t, `{"kind":"mapping_unresolved","code":"fw-csf","version":"2.0","citation":"XX.YY","count":1}`+"\n", string(gapsBytes))

			require.Equal(t, 1, totalGapRows)
			require.Equal(t, []restoredGapSnapshot{
				{Kind: "mapping_unresolved", Class: "public", Code: "fw-csf", Version: "2.0", Subject: "XX.YY", Detail: "1", Blocks: false},
			}, restoredPublicGaps)

			require.Len(t, restoredMappings, 4)
			for i := range restoredMappings {
				require.NotNil(t, restoredMappings[i].FromVersionID)
				restoredMappings[i].FromVersionID = nil
				if restoredMappings[i].Resolved {
					require.NotNil(t, restoredMappings[i].ToVersionID)
					restoredMappings[i].ToVersionID = nil
				} else {
					require.Nil(t, restoredMappings[i].ToVersionID)
				}
			}
			require.Equal(t, []restoredMappingSnapshot{
				{
					ID: 1, Kind: "cross_version",
					FromCode: "fw-csf", FromVer: "2.0", FromCit: "XX",
					ToCode: strPtr("fw-other"), ToVer: strPtr("1"), ToCit: strPtr("described"),
					Relation: "related", Source: "nist-csf-references", Resolved: true,
				},
				{
					ID: 2, Kind: "within_version",
					FromCode: "fw-csf", FromVer: "2.0", FromCit: "XX.YY",
					ToCode: strPtr("fw-csf"), ToVer: strPtr("2.0"), ToCit: strPtr("XX.ZZ"),
					Relation: "moved-to", Source: "nist-csf-withdrawals", Resolved: false,
				},
				{
					ID: 3, Kind: "cross_version",
					FromCode: "fw-csf", FromVer: "2.0", FromCit: "XX.YY-01",
					ToCode: strPtr("iso27001"), ToVer: strPtr("2022"), ToCit: strPtr("A.9.8"),
					Relation: "related", Source: "nist-csf-references", Resolved: true,
				},
				{
					ID: 4, Kind: "cross_version",
					FromCode: "fw-csf", FromVer: "2.0", FromCit: "XX.YY-01",
					ToCode: strPtr("iso27001"), ToVer: strPtr("2022"), ToCit: strPtr("A.9.9"),
					Relation: "related", Source: "nist-csf-references", Resolved: true,
				},
			}, restoredMappings)

			evalIdentityBytes, err := os.ReadFile(filepath.Join(env.base, "evaluate", "identity.jsonl"))
			require.NoError(t, err)
			identity, err := downstream.ReadIdentity(bytes.NewReader(evalIdentityBytes))
			require.NoError(t, err)

			var foundXX bool
			for _, ctrl := range identity.Controls {
				if ctrl.ID == (downstream.ControlKey{Code: "fw-csf", Version: "2.0", Citation: "XX"}) {
					foundXX = true
					require.Equal(t, "function", ctrl.ControlKind)
					require.Equal(t, "invented detail", ctrl.Title.Value)
				}
			}
			require.True(t, foundXX)

			require.Equal(t, []downstream.EdgeRecord{
				{
					EdgeKind: downstream.EdgeCrossVersion,
					From:     downstream.ControlKey{Code: "fw-csf", Version: "2.0", Citation: "XX"},
					To:       downstream.EdgeTarget{Control: &downstream.ControlKey{Code: "fw-other", Version: "1", Citation: "described"}},
					Relation: "related",
					Source:   "nist-csf-references",
					Resolved: true,
				},
				{
					EdgeKind: downstream.EdgeWithinVersion,
					From:     downstream.ControlKey{Code: "fw-csf", Version: "2.0", Citation: "XX.YY"},
					To:       downstream.EdgeTarget{Control: &downstream.ControlKey{Code: "fw-csf", Version: "2.0", Citation: "XX.ZZ"}},
					Relation: "moved-to",
					Source:   "nist-csf-withdrawals",
					Resolved: false,
				},
				{
					EdgeKind: downstream.EdgeCrossVersion,
					From:     downstream.ControlKey{Code: "fw-csf", Version: "2.0", Citation: "XX.YY-01"},
					To:       downstream.EdgeTarget{Control: &downstream.ControlKey{Code: "iso27001", Version: "2022", Citation: "A.9.8"}},
					Relation: "related",
					Source:   "nist-csf-references",
					Resolved: true,
				},
				{
					EdgeKind: downstream.EdgeCrossVersion,
					From:     downstream.ControlKey{Code: "fw-csf", Version: "2.0", Citation: "XX.YY-01"},
					To:       downstream.EdgeTarget{Control: &downstream.ControlKey{Code: "iso27001", Version: "2022", Citation: "A.9.9"}},
					Relation: "related",
					Source:   "nist-csf-references",
					Resolved: true,
				},
			}, identity.Edges)

			reports := readRows[EvaluationReport](t, filepath.Join(env.base, "evaluate", "report.json"))
			require.Len(t, reports, 1)
			require.Equal(t, RestoredEdgesResult{EdgeCount: 4, EvidenceCount: 0, LawBasisCount: 0, Pass: true}, reports[0].RestoredEdges)
			require.True(t, reports[0].Downstream.Pass)

			if prevEdgesBytes != nil {
				require.Equal(t, prevEdgesBytes, edgesBytes)
				require.Equal(t, prevIdentityBytes, evalIdentityBytes)
			}
			prevEdgesBytes = edgesBytes
			prevIdentityBytes = evalIdentityBytes
		})
	}
}
