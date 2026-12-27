package build

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/relate"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

type typedRelateConfig struct {
	licensedTitle                string
	extraUntitledLicensedControl bool
	extraRegistryYAML            string
	reviewedEdges                string
	knowledgeYAML                string
	lawTargets                   []lawinput.ProjectedTarget
}

type typedRelateEnv struct {
	root   string
	source string
	work   string
	base   string
	opts   RunOptions
}

func makeOLIRWorkbookBytes(t *testing.T, rows [][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	t.Cleanup(func() { require.NoError(t, f.Close()) })
	for i, row := range rows {
		cell := fmt.Sprintf("A%d", i+1)
		require.NoError(t, f.SetSheetRow("Sheet1", cell, &row))
	}
	buf, err := f.WriteToBuffer()
	require.NoError(t, err)
	return buf.Bytes()
}

func syntheticControlHash(t *testing.T, code, version, citation, kind string, parent *string, path []string, ordinal int, title string) string {
	t.Helper()
	var parentKey *knowledge.ControlKey
	if parent != nil {
		parentKey = &knowledge.ControlKey{Code: code, Version: version, Citation: *parent}
	}
	if path == nil {
		path = []string{}
	}
	sha, err := knowledge.ControlSHA256(knowledge.ControlRecord{
		ID:          knowledge.ControlKey{Code: code, Version: version, Citation: citation},
		ControlKind: kind,
		Parent:      parentKey,
		Path:        path,
		Ordinal:     ordinal,
		Title:       title,
		Status:      "active",
	})
	require.NoError(t, err)
	return sha
}

func syntheticKnowledgeEntryYAML(id, docKey, anchor, code, version, citation, quote, controlSHA string, target lawinput.ProjectedTarget) string {
	ancestorsYAML := "[]"
	if len(target.Ancestors) > 0 {
		items := make([]string, len(target.Ancestors))
		for i, ancestor := range target.Ancestors {
			items[i] = fmt.Sprintf(`{ anchor: %q, heading_sha256: %q }`, ancestor.Anchor, knowledge.Hash(ancestor.Heading))
		}
		ancestorsYAML = "[" + strings.Join(items, ", ") + "]"
	}
	return fmt.Sprintf(`- id: %q
  kind: control_law_link
  target: { key: %q, anchor: %q }
  claim: { control: { code: %q, version: %q, citation: %q }, relation_kind: related }
  evidence: { quote: %q }
  depends:
    contract: %d
    target:
      number_norm: %q
      text_source: %q
      text_sha256: %q
      heading_sha256: %q
      ancestors: %s
    target_own_sha256: %q
    control_sha256: %q
  reviewed: { date: "2099-11-18", by: "owner", method: "human" }
`, id, docKey, anchor, code, version, citation, quote, knowledge.ContractVersion,
		target.Document.NumberNorm, target.Document.TextSource,
		knowledge.Hash(target.Text), knowledge.Hash(target.Heading),
		ancestorsYAML,
		knowledge.Hash(target.OwnText), controlSHA)
}

func setupTypedRelateEnv(t *testing.T, cfg typedRelateConfig) typedRelateEnv {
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

	licensedTitle := cfg.licensedTitle
	if licensedTitle == "" {
		licensedTitle = "Licensed publisher title A"
	}

	nistData := []byte(`{"catalog":{"groups":[{"id":"ac","title":"Access Control","controls":[{"id":"ac-1","title":"Policy","parts":[{"prose":"NIST AC-1 body"}],"links":[{"rel":"moved-to","href":"#ac-2"},{"rel":"related","href":"#ac-9"},{"rel":"related","href":"#ac-1"}]},{"id":"ac-2","title":"Account Management","parts":[{"prose":"NIST AC-2 body"}]}]}]}}`)
	cisData := []byte(fmt.Sprintf(`{"catalog":{"groups":[{"id":"cis","title":%q,"controls":[{"id":"cis-1","title":%q,"parts":[{"prose":"CIS 1 licensed body"}]}]}]}}`, licensedTitle, licensedTitle))
	isoControls := fmt.Sprintf(`{"id":"a-5-2","props":[{"name":"label","value":"A.5.2"}],"title":%q,"parts":[{"prose":"ISO A.5.2 licensed body"}]}`, licensedTitle)
	isoExpected := 2
	if cfg.extraUntitledLicensedControl {
		isoControls += fmt.Sprintf(`,{"id":"a-5-3","props":[{"name":"label","value":"A.5.3"}],"title":%q,"parts":[{"prose":"ISO A.5.3 licensed body"}]}`, licensedTitle)
		isoExpected = 3
	}
	isoData := []byte(fmt.Sprintf(`{"catalog":{"groups":[{"id":"a","title":%q,"controls":[%s]}]}}`, licensedTitle, isoControls))

	olirData := makeOLIRWorkbookBytes(t, [][]string{
		{"Focal Document Element", "Reference Document Element", "Comments (Optional)"},
		{"AC-1", "A.5.2", "OLIR workbook note"},
		{"malformed-private-row-1", "not-a-citation", "ignored private comment"},
		{"malformed-private-row-2", "not-a-citation", "ignored private comment"},
		{"malformed-private-row-3", "not-a-citation", "ignored private comment"},
	})
	cisWorkbookData := []byte("synthetic cis workbook placeholder")

	require.NoError(t, os.WriteFile(filepath.Join(source, "nist.json"), nistData, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "olir.xlsx"), olirData, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "cis.json"), cisData, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "cis-iso.xlsx"), cisWorkbookData, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "iso.json"), isoData, 0600))

	//nolint:misspell // Registry field names follow the schema.
	regYAML := fmt.Sprintf(`frameworks:
  - code: nist80053
    version: r5
    name: NIST SP 800-53
    publisher: NIST
    language: en
    access: free
    licence_kind: public-domain
    licence_url: https://example.invalid/nist
    ordinal: 1
    citation_scheme: oscal-catalog
    parser: nist-oscal-800-53
    expected_controls: 3
    files:
      - path: nist.json
        sha256: %x
        size: %d
        role: catalog
        format: oscal-json
      - path: olir.xlsx
        sha256: %x
        size: %d
        role: mapping workbook
        format: xlsx
        parser: nist-olir
  - code: ciscontrols
    version: v8.1
    name: CIS Controls
    publisher: CIS
    language: en
    access: licensed
    licence_kind: proprietary
    licence_url: https://example.invalid/cis
    ordinal: 1
    citation_scheme: oscal-catalog
    parser: nist-oscal-800-53
    expected_controls: 2
    files:
      - path: cis.json
        sha256: %x
        size: %d
        role: catalog
        format: oscal-json
      - path: cis-iso.xlsx
        sha256: %x
        size: %d
        role: mapping workbook
        format: xlsx
        parser: cis-iso27001
  - code: iso27001
    version: '2022'
    name: ISO 27001
    publisher: ISO
    language: en
    access: licensed
    licence_kind: proprietary
    licence_url: https://example.invalid/iso
    ordinal: 1
    citation_scheme: iso-ams
    parser: nist-oscal-800-53
    expected_controls: %d
    files:
      - path: iso.json
        sha256: %x
        size: %d
        role: catalog
        format: oscal-json
`, sha256.Sum256(nistData), len(nistData),
		sha256.Sum256(olirData), len(olirData),
		sha256.Sum256(cisData), len(cisData),
		sha256.Sum256(cisWorkbookData), len(cisWorkbookData),
		isoExpected,
		sha256.Sum256(isoData), len(isoData)) + cfg.extraRegistryYAML

	require.NoError(t, os.WriteFile(filepath.Join(root, "sources/frameworks.yaml"), []byte(regYAML), 0600))
	titlesCSV := strings.Join([]string{
		"code,version,citation,title",
		"ciscontrols,v8.1,CIS,Our CIS group",
		"ciscontrols,v8.1,CIS-1,Our CIS 1 title",
		"iso27001,2022,A,Our ISO group",
		"iso27001,2022,A.5.2,Our ISO A.5.2 title",
	}, "\n") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan/titles.csv"), []byte(titlesCSV), 0600))

	if cfg.reviewedEdges != "" {
		require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan/mapping-edges.jsonl"), []byte(cfg.reviewedEdges), 0600))
	}

	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, projectDownstream: syntheticDownstreamProjector, inspectRestored: syntheticRestoredInspector}
	if cfg.knowledgeYAML != "" {
		require.NoError(t, os.WriteFile(filepath.Join(root, "sources/vn-knowledge.yaml"), []byte(cfg.knowledgeYAML), 0600))
		lawDir := filepath.Join(root, "law-vn")
		require.NoError(t, os.Mkdir(lawDir, 0700))
		manifestBytes := []byte(`{"country":"vn","rel":"20990101","sequence":7,"schema_version":9}`)
		bundleBytes := []byte(`{"bundle":"synthetic"}`)
		verified := syntheticLawRelease("vn", "20990101", manifestBytes, bundleBytes)
		verifyRes := syntheticLawVerifyResult(verified)
		opts.LawReleases = []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: lawDir}}
		opts.law = lawRunOptions{
			verify: func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
				return verified, nil
			},
			restore: func(_ context.Context, _ verifiedLawInput, targets []lawinput.Target, _ lawinput.RestoreConfig) (lawinput.Result, error) {
				byKey := map[lawinput.Target]lawinput.ProjectedTarget{}
				for _, pt := range cfg.lawTargets {
					byKey[lawinput.Target{DocumentKey: pt.DocumentKey, Anchor: pt.Anchor}] = pt
				}
				projected := make([]lawinput.ProjectedTarget, len(targets))
				for i, target := range targets {
					if custom, ok := byKey[target]; ok {
						projected[i] = custom
					} else {
						projected[i] = syntheticProjectionForTargets([]lawinput.Target{target}).Targets[0]
					}
				}
				return lawinput.Result{Projection: lawinput.Projection{Version: lawinput.ProjectionVersion, Targets: projected}}, nil
			},
			verifySignature: func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
				return verifyRes, nil
			},
		}
	}
	require.NoError(t, os.MkdirAll(work, 0700))
	realSource, err := filepath.EvalSymlinks(source)
	require.NoError(t, err)
	realWork, err := filepath.EvalSymlinks(work)
	require.NoError(t, err)
	return typedRelateEnv{root: root, source: realSource, work: realWork, base: filepath.Join(realWork, "20990101"), opts: opts}
}

func defaultLawTarget(docKey, anchor, ownText string) lawinput.ProjectedTarget {
	return lawinput.ProjectedTarget{
		DocumentKey: docKey,
		Anchor:      anchor,
		Document: lawinput.ProjectedDocument{
			Present:      true,
			NumberNorm:   "09/2020/tt-nhnn",
			TextSource:   "source_tree",
			TextComplete: true,
			StatusClass:  "in_force",
			StatusBasis:  "source_status",
			IsCurrent:    true,
		},
		Present:   true,
		Text:      ownText + "\nClause 2 text.",
		Heading:   "Article 5",
		Ancestors: []lawinput.ProjectedAncestor{},
		OwnText:   ownText,
	}
}

func runStepsUpTo(t *testing.T, env typedRelateEnv, steps []string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(env.base, 0700))
	opts := env.opts
	opts.state = &runState{}
	req := DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "testrun"}
	for _, step := range steps {
		require.NoError(t, testRunStep(context.Background(), env.base, step, req, env.source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts), step)
	}
}

func runStepsOnce(t *testing.T, env typedRelateEnv, name string, steps []string) {
	t.Helper()
	completeOnce(t, env.work, name, func() error {
		runStepsUpTo(t, env, steps)
		return nil
	})
}

func resealRelateManifest(t *testing.T, base string) {
	t.Helper()
	dir := filepath.Join(base, "relate")
	m := readRows[manifest](t, filepath.Join(dir, "manifest.json"))[0]
	outputs, err := outputHashes(dir)
	require.NoError(t, err)
	m.Outputs = outputs
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), append(raw, '\n'), 0600))
}

func convertRelateToRecipe5(t *testing.T, base string) []byte {
	t.Helper()
	relateDir := filepath.Join(base, "relate")
	edgesPath := filepath.Join(relateDir, "edges.jsonl")
	v3Raw, err := os.ReadFile(edgesPath)
	require.NoError(t, err)
	v2Raw := bytes.ReplaceAll(v3Raw, []byte(`,"text_source":null`), nil)
	require.NoError(t, os.WriteFile(edgesPath, v2Raw, 0600))
	require.NoError(t, os.Remove(filepath.Join(relateDir, knowledgeReportOutput)))
	m := readRows[manifest](t, filepath.Join(relateDir, "manifest.json"))[0]
	m.Recipe = relateRecipeV5()
	outputs, err := outputHashes(relateDir)
	require.NoError(t, err)
	m.Outputs = outputs
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(relateDir, "manifest.json"), append(raw, '\n'), 0600))
	return v2Raw
}

func TestRelate_AllThreeKindsAndExactArtifacts(t *testing.T) {
	parent := "CIS"
	cisSHA := syntheticControlHash(t, "ciscontrols", "v8.1", "CIS-1", "control", &parent, []string{"CIS"}, 2, "Our CIS 1 title")
	lawQuote := "synthetic verified Vietnamese law quote"
	target := defaultLawTarget("vn:vbpl:1", "dieu-5", "Prefix "+lawQuote+" suffix.")
	env := setupTypedRelateEnv(t, typedRelateConfig{
		reviewedEdges: `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n",
		knowledgeYAML: syntheticKnowledgeEntryYAML("law-link-1", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", lawQuote, cisSHA, target),
		lawTargets:    []lawinput.ProjectedTarget{target},
	})
	var out bytes.Buffer
	require.NoError(t, testRunWithOptions(context.Background(), "20990101", &out, fakeEmbedder{}, fakeDatabase{}, env.opts))
	require.Contains(t, out.String(), "evaluate complete")

	relateManifest := readRows[manifest](t, filepath.Join(env.base, "relate/manifest.json"))[0]
	require.Equal(t, 6, relateManifest.Recipe.Version)
	require.Equal(t, "edges/3", relateManifest.Recipe.Parameters["schema"])
	require.Equal(t, "typed/1", relateManifest.Recipe.Parameters["mapping_scope"])
	require.Equal(t, "kind-version-subject-detail/1", relateManifest.Recipe.Parameters["gap_counts"])
	require.Equal(t, knowledge.RulesVersion, relateManifest.Recipe.Parameters["knowledge_rules_version"])

	edgesBytes, err := os.ReadFile(filepath.Join(env.base, "relate/edges.jsonl"))
	require.NoError(t, err)
	wantEdges := strings.Join([]string{
		`{"kind":"cross_version","from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings","resolved":true,"admission":"reviewed_key"}`,
		`{"kind":"control_law","from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"synthetic verified Vietnamese law quote","requires":[],"text_source":null}}`,
		`{"kind":"cross_version","from":{"code":"nist80053","version":"r5","citation":"AC-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"OLIR workbook note","requires":["fw:iso27001:2022"],"text_source":null}}`,
		`{"kind":"within_version","from":{"code":"nist80053","version":"r5","citation":"AC-1"},"to":{"code":"nist80053","version":"r5","citation":"AC-2"},"relation":"moved-to","source":"nist-oscal","resolved":true,"admission":"direct"}`,
		`{"kind":"within_version","from":{"code":"nist80053","version":"r5","citation":"AC-1"},"to":{"code":"nist80053","version":"r5","citation":"AC-9"},"relation":"related","source":"nist-oscal","resolved":false,"admission":"direct"}`,
	}, "\n") + "\n"
	require.Equal(t, wantEdges, string(edgesBytes))

	gapsBytes, err := os.ReadFile(filepath.Join(env.base, "relate/gaps.jsonl"))
	require.NoError(t, err)
	wantGaps := strings.Join([]string{
		`{"kind":"mapping_dropped","code":"nist80053","version":"r5","citation":null,"count":1}`,
		`{"kind":"mapping_unresolved","code":"nist80053","version":"r5","citation":"AC-1","count":1}`,
	}, "\n") + "\n"
	require.Equal(t, wantGaps, string(gapsBytes))

	reportBytes, err := os.ReadFile(filepath.Join(env.base, "relate/knowledge-report.json"))
	require.NoError(t, err)
	require.Equal(t, `[{"id":"law-link-1","kind":"control_law_link","target_key":"vn:vbpl:1","outcome":"applied"}]`+"\n", string(reportBytes))

	require.NotContains(t, out.String(), lawQuote)
	require.NotContains(t, out.String(), "ignored private comment")
	require.NoError(t, filepath.WalkDir(env.base, func(path string, d fs.DirEntry, walkErr error) error {
		require.NoError(t, walkErr)
		if d.IsDir() {
			return nil
		}
		relPath, err := filepath.Rel(env.base, path)
		require.NoError(t, err)
		slash := filepath.ToSlash(relPath)
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		if slash != "snapshot/sources/vn-knowledge.yaml" && slash != "snapshot/law/vn/projection.json" && slash != "relate/edges.jsonl" && slash != "build/frameworks.dump" {
			require.NotContains(t, string(raw), lawQuote, slash)
		}
		if slash != "snapshot/files/olir.xlsx" {
			require.NotContains(t, string(raw), "ignored private comment", slash)
		}
		if filepath.Base(slash) == "gaps.jsonl" {
			for _, g := range readRows[Gap](t, path) {
				require.NotEqual(t, 3, g.Count, slash)
			}
		}
		return nil
	}))
}

func TestRelate_EmptyReportWritesEmptyJSONArray(t *testing.T) {
	env := setupTypedRelateEnv(t, typedRelateConfig{})
	runStepsUpTo(t, env, []string{"snapshot", "parse", "relate"})
	reportBytes, err := os.ReadFile(filepath.Join(env.base, "relate/knowledge-report.json"))
	require.NoError(t, err)
	require.Equal(t, []byte("[]\n"), reportBytes)
}

func TestRelate_StaleEntriesReasonsAndValidationError(t *testing.T) {
	parent := "CIS"
	cisSHA := syntheticControlHash(t, "ciscontrols", "v8.1", "CIS-1", "control", &parent, []string{"CIS"}, 2, "Our CIS 1 title")
	goodTarget := defaultLawTarget("vn:vbpl:1", "dieu-5", "Prefix stale target quote suffix.")
	unavailTarget := defaultLawTarget("vn:vbpl:2", "dieu-1", "Prefix unavailable quote suffix.")
	unavailTarget.Document.BaselineServed = true
	ambigTarget := defaultLawTarget("vn:vbpl:3", "dieu-1", "Prefix ambiguous quote suffix.")
	ambigTarget.TargetAmbiguous = true
	ambigTarget.AnchorAmbiguous = true
	mismatchTarget := defaultLawTarget("vn:vbpl:4", "dieu-1", "Prefix changed own text suffix.")

	//nolint:misspell // Registry field names follow the schema.
	nonReleaseYAML := fmt.Sprintf(`  - code: iso27001
    version: '2013'
    name: ISO 27001 2013
    publisher: ISO
    language: en
    access: licensed
    licence_kind: proprietary
    licence_url: https://example.invalid/iso2013
    ordinal: 2
    citation_scheme: iso-ams
    files:
      - path: iso2013.json
        sha256: %x
        size: 2
        role: catalog
        format: oscal-json
`, sha256.Sum256([]byte("{}")))

	knowledgeYAML := strings.Join([]string{
		syntheticKnowledgeEntryYAML("stale-r1-absent-ver", "vn:vbpl:1", "dieu-5", "otherfw", "v9", "X-1", "stale target quote", cisSHA, goodTarget),
		syntheticKnowledgeEntryYAML("stale-r1-nonrelease", "vn:vbpl:1", "dieu-5", "iso27001", "2013", "A.5.1", "stale target quote", cisSHA, goodTarget),
		syntheticKnowledgeEntryYAML("stale-r1-present", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-99", "stale target quote", cisSHA, goodTarget),
		syntheticKnowledgeEntryYAML("stale-r2-unavail", "vn:vbpl:2", "dieu-1", "ciscontrols", "v8.1", "CIS-1", "unavailable quote", cisSHA, unavailTarget),
		syntheticKnowledgeEntryYAML("stale-r3-ambig", "vn:vbpl:3", "dieu-1", "ciscontrols", "v8.1", "CIS-1", "ambiguous quote", cisSHA, ambigTarget),
		syntheticKnowledgeEntryYAML("stale-r4-dep", "vn:vbpl:4", "dieu-1", "ciscontrols", "v8.1", "CIS-1", "changed own text", "sha256:"+strings.Repeat("0", 64), mismatchTarget),
	}, "")
	env := setupTypedRelateEnv(t, typedRelateConfig{
		extraRegistryYAML: nonReleaseYAML,
		knowledgeYAML:     knowledgeYAML,
		lawTargets:        []lawinput.ProjectedTarget{goodTarget, unavailTarget, ambigTarget, mismatchTarget},
	})
	runStepsUpTo(t, env, []string{"snapshot", "parse", "relate"})

	edges, err := readRelateRows(&snapshotParseInputs{}, env.base)
	require.NoError(t, err)
	for _, edge := range edges {
		require.NotEqual(t, "control_law", edge.Kind)
	}

	var records []knowledge.Record
	reportRaw, err := os.ReadFile(filepath.Join(env.base, "relate/knowledge-report.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(reportRaw, &records))
	require.Equal(t, []knowledge.Record{
		{ID: "stale-r1-absent-ver", Kind: "control_law_link", TargetKey: "vn:vbpl:1", Outcome: "stale", Reason: "1"},
		{ID: "stale-r1-nonrelease", Kind: "control_law_link", TargetKey: "vn:vbpl:1", Outcome: "stale", Reason: "1"},
		{ID: "stale-r1-present", Kind: "control_law_link", TargetKey: "vn:vbpl:1", Outcome: "stale", Reason: "1"},
		{ID: "stale-r2-unavail", Kind: "control_law_link", TargetKey: "vn:vbpl:2", Outcome: "stale", Reason: "2"},
		{ID: "stale-r3-ambig", Kind: "control_law_link", TargetKey: "vn:vbpl:3", Outcome: "stale", Reason: "3"},
		{ID: "stale-r4-dep", Kind: "control_law_link", TargetKey: "vn:vbpl:4", Outcome: "stale", Reason: "4"},
	}, records)

	strPtr := func(s string) *string { return &s }
	gaps := readRows[Gap](t, filepath.Join(env.base, "relate/gaps.jsonl"))
	require.Equal(t, []Gap{
		{Kind: "knowledge_stale", Code: "ciscontrols", Version: "v8.1", Citation: strPtr("stale-r1-present"), Count: 1, Detail: "1:1"},
		{Kind: "knowledge_stale", Code: "ciscontrols", Version: "v8.1", Citation: strPtr("stale-r2-unavail"), Count: 1, Detail: "1:2"},
		{Kind: "knowledge_stale", Code: "ciscontrols", Version: "v8.1", Citation: strPtr("stale-r3-ambig"), Count: 1, Detail: "1:3"},
		{Kind: "knowledge_stale", Code: "ciscontrols", Version: "v8.1", Citation: strPtr("stale-r4-dep"), Count: 1, Detail: "1:4"},
		{Kind: "mapping_dropped", Code: "nist80053", Version: "r5", Count: 1},
		{Kind: "mapping_unresolved", Code: "nist80053", Version: "r5", Citation: strPtr("AC-1"), Count: 1},
	}, gaps)

	t.Run("validation error fails step and writes nothing", func(t *testing.T) {
		badEnv := setupTypedRelateEnv(t, typedRelateConfig{
			knowledgeYAML: syntheticKnowledgeEntryYAML("bad-quote-1", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", "quote absent from own text", cisSHA, goodTarget),
			lawTargets:    []lawinput.ProjectedTarget{goodTarget},
		})
		runStepsUpTo(t, badEnv, []string{"snapshot", "parse"})
		opts := badEnv.opts
		opts.state = &runState{}
		req := DatabaseRequest{WorkDir: badEnv.work, Rel: "20990101", RunID: "badrun"}
		err := testRunStep(context.Background(), badEnv.base, "relate", req, badEnv.source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
		require.ErrorContains(t, err, "validate control-law links")
		require.NoDirExists(t, filepath.Join(badEnv.base, "relate"))
	})
}

func TestRelate_VerifyArtifactRejectsEveryTamperOnResumeAndLoad(t *testing.T) {
	parent := "CIS"
	cisSHA := syntheticControlHash(t, "ciscontrols", "v8.1", "CIS-1", "control", &parent, []string{"CIS"}, 2, "Our CIS 1 title")
	lawQuote := "synthetic verified Vietnamese law quote"
	target := defaultLawTarget("vn:vbpl:1", "dieu-5", "Prefix "+lawQuote+" suffix.")

	for _, tc := range []struct {
		name    string
		tamper  func(t *testing.T, dir string)
		wantErr string
	}{
		{
			name: "extra key",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "edges.jsonl")
				raw, err := os.ReadFile(p)
				require.NoError(t, err)
				extra := `{"kind":"within_version","from":{"code":"nist80053","version":"r5","citation":"AC-2"},"to":{"code":"nist80053","version":"r5","citation":"AC-1"},"relation":"related","source":"nist-oscal","resolved":true,"admission":"direct"}` + "\n"
				require.NoError(t, os.WriteFile(p, append(raw, extra...), 0600))
			},
			wantErr: "relate artifact has extra edge key",
		},
		{
			name: "removed key",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "edges.jsonl")
				raw, err := os.ReadFile(p)
				require.NoError(t, err)
				lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
				require.NoError(t, os.WriteFile(p, []byte(strings.Join(lines[1:], "\n")+"\n"), 0600))
			},
			wantErr: "relate artifact missing edge key",
		},
		{
			name: "rows out of order",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "edges.jsonl")
				raw, err := os.ReadFile(p)
				require.NoError(t, err)
				lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
				lines[0], lines[1] = lines[1], lines[0]
				require.NoError(t, os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0600))
			},
			wantErr: "edges out of order",
		},
		{
			name: "bytes-only difference",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "edges.jsonl")
				raw, err := os.ReadFile(p)
				require.NoError(t, err)
				replaced := strings.Replace(string(raw), `{"kind":"cross_version"`, `{"kind": "cross_version"`, 1)
				require.NotEqual(t, string(raw), replaced)
				require.NoError(t, os.WriteFile(p, []byte(replaced), 0600))
			},
			wantErr: "relate artifact edges bytes mismatch",
		},
		{
			name: "changed admission marker",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "edges.jsonl")
				raw, err := os.ReadFile(p)
				require.NoError(t, err)
				replaced := strings.Replace(string(raw), `"source":"nist-oscal","resolved":true,"admission":"direct"`, `"source":"nist-oscal","resolved":true,"admission":"reviewed_key"`, 1)
				require.NotEqual(t, string(raw), replaced)
				require.NoError(t, os.WriteFile(p, []byte(replaced), 0600))
			},
			wantErr: "relate artifact admission mismatch",
		},
		{
			name: "changed resolved",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "edges.jsonl")
				raw, err := os.ReadFile(p)
				require.NoError(t, err)
				replaced := strings.Replace(string(raw), `"source":"nist-oscal","resolved":false`, `"source":"nist-oscal","resolved":true`, 1)
				require.NotEqual(t, string(raw), replaced)
				require.NoError(t, os.WriteFile(p, []byte(replaced), 0600))
			},
			wantErr: "relate artifact resolution mismatch",
		},
		{
			name: "changed evidence value",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "edges.jsonl")
				raw, err := os.ReadFile(p)
				require.NoError(t, err)
				replaced := strings.Replace(string(raw), `"OLIR workbook note"`, `"Tampered workbook note"`, 1)
				require.NotEqual(t, string(raw), replaced)
				require.NoError(t, os.WriteFile(p, []byte(replaced), 0600))
			},
			wantErr: "relate artifact evidence mismatch",
		},
		{
			name: "changed requires",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "edges.jsonl")
				raw, err := os.ReadFile(p)
				require.NoError(t, err)
				replaced := strings.Replace(string(raw), `"requires":["fw:iso27001:2022"]`, `"requires":[]`, 1)
				require.NotEqual(t, string(raw), replaced)
				require.NoError(t, os.WriteFile(p, []byte(replaced), 0600))
			},
			wantErr: "relate artifact evidence requires mismatch",
		},
		{
			name: "changed text_source",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "edges.jsonl")
				raw, err := os.ReadFile(p)
				require.NoError(t, err)
				replaced := strings.Replace(string(raw), `"requires":["fw:iso27001:2022"],"text_source":null`, `"requires":["fw:iso27001:2022"],"text_source":"ocr"`, 1)
				require.NotEqual(t, string(raw), replaced)
				require.NoError(t, os.WriteFile(p, []byte(replaced), 0600))
			},
			wantErr: "relate artifact evidence text_source mismatch",
		},
		{
			name: "changed gaps file",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "gaps.jsonl")
				require.NoError(t, os.WriteFile(p, []byte(`{"kind":"mapping_dropped","code":"nist80053","version":"r5","count":9}`+"\n"), 0600))
			},
			wantErr: "relate artifact gaps mismatch",
		},
		{
			name: "changed report",
			tamper: func(t *testing.T, dir string) {
				p := filepath.Join(dir, "knowledge-report.json")
				require.NoError(t, os.WriteFile(p, []byte("[]\n"), 0600))
			},
			wantErr: "relate artifact knowledge report mismatch",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := setupTypedRelateEnv(t, typedRelateConfig{
				reviewedEdges: `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n",
				knowledgeYAML: syntheticKnowledgeEntryYAML("law-link-1", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", lawQuote, cisSHA, target),
				lawTargets:    []lawinput.ProjectedTarget{target},
			})
			runStepsOnce(t, env, "relate with a law link", []string{"snapshot", "parse", "relate", "chunk", "embed"})
			tc.tamper(t, filepath.Join(env.base, "relate"))
			resealRelateManifest(t, env.base)

			opts := env.opts
			opts.state = &runState{}
			req := DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "resume"}
			err := testRunStep(context.Background(), env.base, "relate", req, env.source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
			require.ErrorContains(t, err, tc.wantErr)

			frozen, err := readSnapshotParseInputs(env.base, parse.Default())
			require.NoError(t, err)
			frozen.ocr = &fakeCapture{}
			_, err = readDatabaseInputs(env.base, frozen)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestCompareTypedEdges_Guards(t *testing.T) {
	a := relate.TypedEdge{
		Kind:      "within_version",
		From:      relate.Key{Code: "nist80053", Version: "r5", Citation: "AC-1"},
		Control:   &relate.Key{Code: "nist80053", Version: "r5", Citation: "AC-2"},
		Relation:  "moved-to",
		Source:    "nist-oscal",
		Resolved:  true,
		Admission: "direct",
	}
	require.ErrorContains(t, compareTypedEdges([]relate.TypedEdge{a, a}, []relate.TypedEdge{a}, true), "relate artifact has duplicate edge key")
	wrongKind := a
	wrongKind.Kind = "cross_version"
	require.ErrorContains(t, compareTypedEdges([]relate.TypedEdge{wrongKind}, []relate.TypedEdge{a}, true), "relate artifact kind mismatch")
	require.ErrorContains(t, compareTypedEdges([]relate.TypedEdge{a}, []relate.TypedEdge{a, a}, true), "relate artifact edge count mismatch")
}

func TestRelate_LicensedTitlePerturbationInvariant(t *testing.T) {
	parent := "CIS"
	cisSHA := syntheticControlHash(t, "ciscontrols", "v8.1", "CIS-1", "control", &parent, []string{"CIS"}, 2, "Our CIS 1 title")
	lawQuote := "synthetic verified Vietnamese law quote"
	target := defaultLawTarget("vn:vbpl:1", "dieu-5", "Prefix "+lawQuote+" suffix.")
	reviewed := `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n"
	knowledgeYAML := syntheticKnowledgeEntryYAML("law-link-1", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", lawQuote, cisSHA, target)

	envA := setupTypedRelateEnv(t, typedRelateConfig{
		licensedTitle: "Original publisher title alpha",
		reviewedEdges: reviewed,
		knowledgeYAML: knowledgeYAML,
		lawTargets:    []lawinput.ProjectedTarget{target},
	})
	runStepsUpTo(t, envA, []string{"snapshot", "parse", "relate"})

	envB := setupTypedRelateEnv(t, typedRelateConfig{
		licensedTitle: "Mutated completely different publisher title omega",
		reviewedEdges: reviewed,
		knowledgeYAML: knowledgeYAML,
		lawTargets:    []lawinput.ProjectedTarget{target},
	})
	runStepsUpTo(t, envB, []string{"snapshot", "parse", "relate"})

	for _, name := range []string{"edges.jsonl", "gaps.jsonl", "knowledge-report.json"} {
		a, err := os.ReadFile(filepath.Join(envA.base, "relate", name))
		require.NoError(t, err)
		b, err := os.ReadFile(filepath.Join(envB.base, "relate", name))
		require.NoError(t, err)
		require.Equal(t, string(a), string(b), name)
	}
}

func TestRelate_ResumePreservesRecipe4And5AndRefusesInvalidDispatch(t *testing.T) {
	t.Run("recipe 4 preserved without rewriting", func(t *testing.T) {
		work := completedFixture(t)
		base := filepath.Join(work, "20990101")
		relateDir := filepath.Join(base, "relate")
		edgesPath := filepath.Join(relateDir, "edges.jsonl")
		legacyEdge := []byte(`{"from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-beta","version":"v1","citation":"A-2"},"relation":"related","source":"nist-olir","resolved":true}` + "\n")
		require.NoError(t, os.WriteFile(edgesPath, legacyEdge, 0600))
		require.NoError(t, os.WriteFile(filepath.Join(relateDir, "gaps.jsonl"), nil, 0600))
		require.NoError(t, os.Remove(filepath.Join(relateDir, knowledgeReportOutput)))
		m := readRows[manifest](t, filepath.Join(relateDir, "manifest.json"))[0]
		m.Recipe = relateRecipeV4()
		outputs, err := outputHashes(relateDir)
		require.NoError(t, err)
		m.Outputs = outputs
		raw, err := json.Marshal(m)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(relateDir, "manifest.json"), append(raw, '\n'), 0600))

		realBase, err := checkedDir(base)
		require.NoError(t, err)
		realWork, err := checkedDir(work)
		require.NoError(t, err)
		realSource, err := checkedDir(os.Getenv("FRAMEWORKS_SOURCE_DIR"))
		require.NoError(t, err)
		infoBefore, err := os.Stat(edgesPath)
		require.NoError(t, err)
		opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, projectDownstream: syntheticDownstreamProjector, inspectRestored: syntheticRestoredInspector, state: &runState{}}
		var out bytes.Buffer
		require.NoError(t, testRunStep(context.Background(), realBase, "relate", DatabaseRequest{WorkDir: realWork, Rel: "20990101", RunID: "r4"}, realSource, &out, fakeEmbedder{}, fakeDatabase{}, opts))
		require.Contains(t, out.String(), "relate skipped")
		infoAfter, err := os.Stat(edgesPath)
		require.NoError(t, err)
		require.True(t, os.SameFile(infoBefore, infoAfter))
		gotBytes, err := os.ReadFile(edgesPath)
		require.NoError(t, err)
		require.Equal(t, legacyEdge, gotBytes)
	})

	t.Run("valid recipe 5 resumes and loads without knowledge report", func(t *testing.T) {
		env := setupTypedRelateEnv(t, typedRelateConfig{
			reviewedEdges: `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n",
		})
		runStepsOnce(t, env, "relate with a reviewed edge", []string{"snapshot", "parse", "relate", "chunk", "embed"})
		v2Raw := convertRelateToRecipe5(t, env.base)

		edgesPath := filepath.Join(env.base, "relate/edges.jsonl")
		infoBefore, err := os.Stat(edgesPath)
		require.NoError(t, err)
		opts := env.opts
		opts.state = &runState{}
		var out bytes.Buffer
		require.NoError(t, testRunStep(context.Background(), env.base, "relate", DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "r5"}, env.source, &out, fakeEmbedder{}, fakeDatabase{}, opts))
		require.Contains(t, out.String(), "relate skipped")
		infoAfter, err := os.Stat(edgesPath)
		require.NoError(t, err)
		require.True(t, os.SameFile(infoBefore, infoAfter))
		require.NoFileExists(t, filepath.Join(env.base, "relate", knowledgeReportOutput))
		gotBytes, err := os.ReadFile(edgesPath)
		require.NoError(t, err)
		require.Equal(t, v2Raw, gotBytes)

		frozen, err := readSnapshotParseInputs(env.base, parse.Default())
		require.NoError(t, err)
		frozen.ocr = &fakeCapture{}
		d, err := readDatabaseInputs(env.base, frozen)
		require.NoError(t, err)
		require.Len(t, d.edges, 4)
	})

	t.Run("tampered recipe 5 refused on resume and load", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			tamper  func(t *testing.T, dir string)
			wantErr string
		}{
			{
				name: "extra key",
				tamper: func(t *testing.T, dir string) {
					p := filepath.Join(dir, "edges.jsonl")
					raw, err := os.ReadFile(p)
					require.NoError(t, err)
					extra := `{"kind":"within_version","from":{"code":"nist80053","version":"r5","citation":"AC-2"},"to":{"code":"nist80053","version":"r5","citation":"AC-1"},"relation":"related","source":"nist-oscal","resolved":true,"admission":"direct"}` + "\n"
					require.NoError(t, os.WriteFile(p, append(raw, extra...), 0600))
				},
				wantErr: "relate artifact has extra edge key",
			},
			{
				name: "removed key",
				tamper: func(t *testing.T, dir string) {
					p := filepath.Join(dir, "edges.jsonl")
					raw, err := os.ReadFile(p)
					require.NoError(t, err)
					lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
					require.NoError(t, os.WriteFile(p, []byte(strings.Join(lines[1:], "\n")+"\n"), 0600))
				},
				wantErr: "relate artifact missing edge key",
			},
			{
				name: "changed admission",
				tamper: func(t *testing.T, dir string) {
					p := filepath.Join(dir, "edges.jsonl")
					raw, err := os.ReadFile(p)
					require.NoError(t, err)
					replaced := strings.Replace(string(raw), `"source":"nist-oscal","resolved":true,"admission":"direct"`, `"source":"nist-oscal","resolved":true,"admission":"reviewed_key"`, 1)
					require.NotEqual(t, string(raw), replaced)
					require.NoError(t, os.WriteFile(p, []byte(replaced), 0600))
				},
				wantErr: "relate artifact admission mismatch",
			},
			{
				name: "changed resolved",
				tamper: func(t *testing.T, dir string) {
					p := filepath.Join(dir, "edges.jsonl")
					raw, err := os.ReadFile(p)
					require.NoError(t, err)
					replaced := strings.Replace(string(raw), `"source":"nist-oscal","resolved":false`, `"source":"nist-oscal","resolved":true`, 1)
					require.NotEqual(t, string(raw), replaced)
					require.NoError(t, os.WriteFile(p, []byte(replaced), 0600))
				},
				wantErr: "relate artifact resolution mismatch",
			},
			{
				name: "trailing duplicate row",
				tamper: func(t *testing.T, dir string) {
					p := filepath.Join(dir, "edges.jsonl")
					raw, err := os.ReadFile(p)
					require.NoError(t, err)
					lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
					lines = append(lines, lines[len(lines)-1])
					require.NoError(t, os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0600))
				},
				wantErr: "edges out of order",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				env := setupTypedRelateEnv(t, typedRelateConfig{
					reviewedEdges: `{"from":{"code":"ciscontrols","version":"v8.1","citation":"CIS-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"equivalent","source":"cis-v8.1-mappings"}` + "\n",
				})
				runStepsOnce(t, env, "relate with a reviewed edge", []string{"snapshot", "parse", "relate", "chunk", "embed"})
				convertRelateToRecipe5(t, env.base)
				tc.tamper(t, filepath.Join(env.base, "relate"))
				resealRelateManifest(t, env.base)

				opts := env.opts
				opts.state = &runState{}
				err := testRunStep(context.Background(), env.base, "relate", DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "r5-tamper"}, env.source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
				require.ErrorContains(t, err, tc.wantErr)

				frozen, err := readSnapshotParseInputs(env.base, parse.Default())
				require.NoError(t, err)
				frozen.ocr = &fakeCapture{}
				_, err = readDatabaseInputs(env.base, frozen)
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})

	t.Run("recipe 5 refuses knowledge_stale gap and non-empty knowledge report", func(t *testing.T) {
		parent := "CIS"
		cisSHA := syntheticControlHash(t, "ciscontrols", "v8.1", "CIS-1", "control", &parent, []string{"CIS"}, 2, "Our CIS 1 title")
		lawQuote := "synthetic verified Vietnamese law quote"
		goodTarget := defaultLawTarget("vn:vbpl:1", "dieu-5", "Prefix "+lawQuote+" suffix.")
		staleTarget := defaultLawTarget("vn:vbpl:2", "dieu-1", "Prefix stale target quote suffix.")
		staleTarget.Document.BaselineServed = true

		for _, tc := range []struct {
			name          string
			knowledgeYAML string
			targets       []lawinput.ProjectedTarget
			wantErr       string
		}{
			{
				name:          "knowledge_stale gap",
				knowledgeYAML: syntheticKnowledgeEntryYAML("stale-r2-r5", "vn:vbpl:2", "dieu-1", "ciscontrols", "v8.1", "CIS-1", "stale target quote", cisSHA, staleTarget),
				targets:       []lawinput.ProjectedTarget{staleTarget},
				wantErr:       "recipe 5 artifact cannot carry knowledge_stale gaps",
			},
			{
				name:          "non-empty knowledge report",
				knowledgeYAML: syntheticKnowledgeEntryYAML("applied-r5", "vn:vbpl:1", "dieu-5", "ciscontrols", "v8.1", "CIS-1", lawQuote, cisSHA, goodTarget),
				targets:       []lawinput.ProjectedTarget{goodTarget},
				wantErr:       "recipe 5 artifact cannot carry knowledge report records",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				env := setupTypedRelateEnv(t, typedRelateConfig{
					knowledgeYAML: tc.knowledgeYAML,
					lawTargets:    tc.targets,
				})
				runStepsUpTo(t, env, []string{"snapshot", "parse", "relate", "chunk", "embed"})
				convertRelateToRecipe5(t, env.base)

				opts := env.opts
				opts.state = &runState{}
				err := testRunStep(context.Background(), env.base, "relate", DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "r5-c1"}, env.source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
				require.ErrorContains(t, err, tc.wantErr)

				frozen, err := readSnapshotParseInputs(env.base, parse.Default())
				require.NoError(t, err)
				frozen.ocr = &fakeCapture{}
				_, err = readDatabaseInputs(env.base, frozen)
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
	})

	t.Run("unknown and mismatched recipe dispatch refused on resume and load", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			version int
			schema  string
		}{
			{"version 3", 3, "edges/3"},
			{"version 7", 7, "edges/3"},
			{"6 with edges/2", 6, "edges/2"},
			{"5 with edges/3", 5, "edges/3"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				env := setupTypedRelateEnv(t, typedRelateConfig{})
				runStepsOnce(t, env, "relate without inputs", []string{"snapshot", "parse", "relate", "chunk", "embed"})
				path := filepath.Join(env.base, "relate/manifest.json")
				m := readRows[manifest](t, path)[0]
				m.Recipe.Version = tc.version
				m.Recipe.Parameters["schema"] = tc.schema
				raw, err := json.Marshal(m)
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(path, append(raw, '\n'), 0600))

				opts := env.opts
				opts.state = &runState{}
				err = testRunStep(context.Background(), env.base, "relate", DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "bad-dispatch"}, env.source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
				require.ErrorContains(t, err, "unsupported relate recipe")

				frozen, err := readSnapshotParseInputs(env.base, parse.Default())
				require.NoError(t, err)
				frozen.ocr = &fakeCapture{}
				_, err = readDatabaseInputs(env.base, frozen)
				require.ErrorContains(t, err, "unsupported relate recipe")
			})
		}
	})
}

func TestRelate_ReviewedRowForDirectSourceRefused(t *testing.T) {
	env := setupTypedRelateEnv(t, typedRelateConfig{
		reviewedEdges: `{"from":{"code":"nist80053","version":"r5","citation":"AC-1"},"to":{"code":"iso27001","version":"2022","citation":"A.5.2"},"relation":"related","source":"nist-olir"}` + "\n",
	})
	runStepsUpTo(t, env, []string{"snapshot", "parse"})
	opts := env.opts
	opts.state = &runState{}
	req := DatabaseRequest{WorkDir: env.work, Rel: "20990101", RunID: "direct-refuse"}
	err := testRunStep(context.Background(), env.base, "relate", req, env.source, &bytes.Buffer{}, fakeEmbedder{}, fakeDatabase{}, opts)
	require.ErrorContains(t, err, "reviewed key not allowed for direct source")
	require.NoDirExists(t, filepath.Join(env.base, "relate"))
}

func TestRelate_MissingFrozenDirectSourceFails(t *testing.T) {
	env := setupTypedRelateEnv(t, typedRelateConfig{})
	runStepsUpTo(t, env, []string{"snapshot", "parse"})

	require.FileExists(t, filepath.Join(env.source, "olir.xlsx"))
	require.NoError(t, os.Remove(filepath.Join(env.base, "snapshot/files/olir.xlsx")))
	snapPath := filepath.Join(env.base, "snapshot/manifest.json")
	snap := readRows[manifest](t, snapPath)[0]
	delete(snap.Inputs, "files/olir.xlsx")
	delete(snap.Outputs, "files/olir.xlsx")
	snapRaw, err := json.Marshal(snap)
	require.NoError(t, err)
	snapRaw = append(snapRaw, '\n')
	require.NoError(t, os.WriteFile(snapPath, snapRaw, 0600))

	parsePath := filepath.Join(env.base, "parse/manifest.json")
	pm := readRows[manifest](t, parsePath)[0]
	snapHash := digest(snapRaw)
	pm.Inputs["snapshot/manifest.json"] = &snapHash
	pmRaw, err := json.Marshal(pm)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(parsePath, append(pmRaw, '\n'), 0600))

	outDir := t.TempDir()
	err = relateStep(context.Background(), env.base, outDir, testStepSnapshot(t, env.base, parse.Default()))
	require.ErrorContains(t, err, "frozen direct source missing")
	entries, err := os.ReadDir(outDir)
	require.NoError(t, err)
	require.Empty(t, entries)
}
