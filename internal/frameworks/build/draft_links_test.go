package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/linkcheck"
	"danny.vn/trachuan/internal/knowledge"
	"github.com/stretchr/testify/require"
)

func syntheticDraftEntry(id, docKey, anchor, code, version, citation, quote string) string {
	return fmt.Sprintf(`- id: %q
  kind: "control_law_link"
  target: { key: %q, anchor: %q }
  claim:
    control: { code: %q, version: %q, citation: %q }
    relation_kind: "related"
  evidence: { quote: %q }
  reviewed: { date: "2099-11-18", by: "owner", method: "human" }
`, id, docKey, anchor, code, version, citation, quote)
}

func draftLawSeams(t *testing.T, targets []lawinput.ProjectedTarget, wantTargets []lawinput.Target) (lawRunOptions, *lawSeamCounters, *fakeVerifiedLaw) {
	t.Helper()
	manifestBytes := []byte(`{"country":"vn","rel":"20990101","synthetic":"manifest"}`)
	bundleBytes := []byte(`{"synthetic":"bundle"}`)
	fake := syntheticLawRelease("vn", "20990101", manifestBytes, bundleBytes)
	var counts lawSeamCounters
	lawOpts := refusingLawSeams(&counts)
	lawOpts.verify = func(_ context.Context, sel lawinput.Selection) (verifiedLawInput, error) {
		counts.verify++
		require.Equal(t, lawinput.Selection{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}, sel)
		return fake, nil
	}
	lawOpts.restore = func(_ context.Context, verified verifiedLawInput, gotTargets []lawinput.Target, _ lawinput.RestoreConfig) (lawinput.Result, error) {
		counts.restore++
		require.Same(t, fake, verified)
		if wantTargets != nil {
			require.Equal(t, wantTargets, gotTargets)
		}
		return lawinput.Result{
			Release:       fake.release,
			ManifestBytes: bytes.Clone(manifestBytes),
			BundleBytes:   bytes.Clone(bundleBytes),
			Projection:    lawinput.Projection{Version: lawinput.ProjectionVersion, Targets: targets},
		}, nil
	}
	return lawOpts, &counts, fake
}

func requireNoLeaks(t *testing.T, stdout, stderr string, err error, extra ...string) {
	t.Helper()
	sentinels := append([]string{
		"private body",
		"child body",
		"Our title",
		"publisher private title",
		"publisher family fw-alpha",
		"publisher child",
		"SENTINEL_ANCESTOR_HEADING",
		"BAD_SENTINEL_ID",
		"sentinel_unknown_field",
		"sentinel_unknown_val",
		"batch-sentinel-xyz",
	}, extra...)
	for _, secret := range sentinels {
		if secret == "" {
			continue
		}
		require.NotContains(t, stdout, secret)
		require.NotContains(t, stderr, secret)
		if err != nil {
			require.NotContains(t, err.Error(), secret)
		}
	}
}

func TestDraftLinks_RoundTripAndDeterministic(t *testing.T) {
	work := fixture(t)
	existingQuote := "synthetic existing admitted quote text"
	existingPT := baseProjectedTarget("vn:vbpl:1", "dieu-1", "full "+existingQuote, "Điều 1", "own "+existingQuote)
	existingPT.Document.NumberNorm = "10/2020/ND-CP"
	existingPT.Document.TextSource = "source_tree"
	parent := "A"
	controlSHA := fixtureControlSHA(t, "fw-alpha", "v1", "A-2", "control", &parent, []string{"A"}, 2, "Our title")
	existingDecision := syntheticReviewDecisionEntry("dec-001")
	existingLink := matchingLawEntryYAML("link-005", "vn:vbpl:1", "dieu-1", "fw-alpha", "v1", "A-2", existingQuote, existingPT, controlSHA)
	existingKnowledge := existingDecision + existingLink
	require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(existingKnowledge), 0600))

	quoteAfter := `Điều 5: "tổ chức" phải lưu trữ nhật ký hệ thống đầy đủ, chính xác và bảo đảm tính toàn vẹn dữ liệu trong suốt thời hạn quy định theo pháp luật hiện hành về an toàn thông tin`
	ptAfter := baseProjectedTarget("vn:vbpl:2", "dieu-5", "full "+quoteAfter+"\nKhoản 2 riêng biệt", "Điều 5", "own "+quoteAfter)
	ptAfter.Document.NumberNorm = "09/2020/TT-NHNN"
	ptAfter.Document.TextSource = "source_tree"
	ptAfter.Ancestors = []lawinput.ProjectedAncestor{{Anchor: "chuong-i", Heading: "Chương I"}}

	quoteBefore := "synthetic before-existing model-adjudicated quote text"
	ptBefore := baseProjectedTarget("vn:vbpl:3", "dieu-9", "full "+quoteBefore, "Điều 9", "own "+quoteBefore)
	ptBefore.Document.NumberNorm = "85/2016/ND-CP"
	ptBefore.Document.TextSource = "html_transcription"

	draftsContent := syntheticDraftEntry("link-009", "vn:vbpl:2", "dieu-5", "fw-alpha", "v1", "A-2", quoteAfter) +
		fmt.Sprintf(`- id: "link-001"
  kind: "control_law_link"
  target: { key: "vn:vbpl:3", anchor: "dieu-9" }
  claim:
    control: { code: "fw-alpha", version: "v1", citation: "A" }
    relation_kind: "related"
  evidence: { quote: %q }
  reviewed:
    date: "2099-11-19"
    by: "primary"
    method: "model-adjudicated"
    batch: "batch-draft"
    sample_read: 2
    sample_of: 10
`, quoteBefore)
	draftsPath := filepath.Join(t.TempDir(), "drafts.yaml")
	require.NoError(t, os.WriteFile(draftsPath, []byte(draftsContent), 0600))

	wantTargets := []lawinput.Target{
		{DocumentKey: "vn:vbpl:1", Anchor: "dieu-1"},
		{DocumentKey: "vn:vbpl:2", Anchor: "dieu-5"},
		{DocumentKey: "vn:vbpl:3", Anchor: "dieu-9"},
	}
	projected := []lawinput.ProjectedTarget{existingPT, ptAfter, ptBefore}

	runOnce := func() string {
		lawOpts, counts, fake := draftLawSeams(t, projected, wantTargets)
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
			law:         lawOpts,
		}
		var out, errout bytes.Buffer
		err := testDraftLinks(context.Background(), draftsPath, &out, &errout, opts)
		require.NoError(t, err, errout.String())
		require.Empty(t, errout.String())
		require.Equal(t, 1, counts.verify)
		require.Equal(t, 1, counts.restore)
		require.Zero(t, counts.sig)
		require.Equal(t, 1, fake.closed)
		requireNoScratchDirs(t, work, "tmp")
		return out.String()
	}

	firstOut := runOnce()
	secondOut := runOnce()
	require.Equal(t, firstOut, secondOut)

	gotRepoKnowledge, err := os.ReadFile("sources/vn-knowledge.yaml")
	require.NoError(t, err)
	require.Equal(t, existingKnowledge, string(gotRepoKnowledge))

	idx1 := strings.Index(firstOut, `- id: "link-001"`)
	idx9 := strings.Index(firstOut, `- id: "link-009"`)
	require.Equal(t, 0, idx1)
	require.Greater(t, idx9, idx1)

	parsedOnly, err := knowledge.Parse("vn", []byte(firstOut))
	require.NoError(t, err)
	require.Len(t, parsedOnly.ControlLawLinks, 2)
	require.Equal(t, "link-001", parsedOnly.ControlLawLinks[0].ID)
	require.Equal(t, "model-adjudicated", parsedOnly.ControlLawLinks[0].Reviewed.Method)
	require.Equal(t, "batch-draft", parsedOnly.ControlLawLinks[0].Reviewed.Batch)
	require.Equal(t, 2, parsedOnly.ControlLawLinks[0].Reviewed.SampleRead)
	require.Equal(t, 10, parsedOnly.ControlLawLinks[0].Reviewed.SampleOf)
	require.Equal(t, "link-009", parsedOnly.ControlLawLinks[1].ID)
	require.Equal(t, "human", parsedOnly.ControlLawLinks[1].Reviewed.Method)

	mergedReal := existingDecision + firstOut[:idx9] + existingLink + firstOut[idx9:]
	parsedMerged, err := knowledge.Parse("vn", []byte(mergedReal))
	require.NoError(t, err)
	require.Len(t, parsedMerged.ControlLawLinks, 3)

	require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(mergedReal), 0600))
	checkLawOpts, _, _ := draftLawSeams(t, projected, wantTargets)
	var checkOut bytes.Buffer
	err = testCheckLinks(context.Background(), &checkOut, RunOptions{
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
		law:         checkLawOpts,
	})
	require.NoError(t, err)
	require.Contains(t, checkOut.String(), `"id":"link-001"`)
	require.Contains(t, checkOut.String(), `"id":"link-005"`)
	require.Contains(t, checkOut.String(), `"id":"link-009"`)
	require.NotContains(t, checkOut.String(), `"outcome":"stale"`)
}

func TestDraftLinks_GoldenYAMLAndIndependentHashes(t *testing.T) {
	work := fixture(t)
	quoteA := "synthetic golden quote one"
	ptA := baseProjectedTarget("vn:vbpl:1", "dieu-5", "full text "+quoteA+"\nclause child", "Điều 5", "own text "+quoteA)
	ptA.Document.NumberNorm = "09/2020/TT-NHNN"
	ptA.Document.TextSource = "source_tree"
	ptA.Ancestors = []lawinput.ProjectedAncestor{{Anchor: "chuong-i", Heading: "Chương I"}}

	quoteB := "synthetic golden quote two"
	ptB := baseProjectedTarget("vn:vbpl:2", "dieu-7", "full text "+quoteB, "Điều 7", "own text "+quoteB)
	ptB.Document.NumberNorm = "85/2016/ND-CP"
	ptB.Document.TextSource = "html_transcription"

	parent := "A"
	wantControlSHA, err := knowledge.ControlSHA256(knowledge.ControlRecord{
		ID:          knowledge.ControlKey{Code: "fw-alpha", Version: "v1", Citation: "A-2"},
		ControlKind: "control",
		Parent:      &knowledge.ControlKey{Code: "fw-alpha", Version: "v1", Citation: parent},
		Path:        []string{"A"},
		Ordinal:     2,
		Title:       "Our title",
		Status:      "active",
	})
	require.NoError(t, err)

	wantControlSHA2, err := knowledge.ControlSHA256(knowledge.ControlRecord{
		ID:          knowledge.ControlKey{Code: "fw-alpha", Version: "v1", Citation: "A"},
		ControlKind: "family",
		Parent:      nil,
		Path:        []string{},
		Ordinal:     1,
		Title:       "",
		Status:      "active",
	})
	require.NoError(t, err)

	draftsPath := filepath.Join(t.TempDir(), "drafts.yaml")
	draftsYAML := fmt.Sprintf(`- id: "link-002"
  kind: "control_law_link"
  target: { key: "vn:vbpl:2", anchor: "dieu-7" }
  claim:
    control: { code: "fw-alpha", version: "v1", citation: "A" }
    relation_kind: "related"
  evidence: { quote: %q }
  reviewed:
    date: "2099-11-19"
    by: "primary"
    method: "model-adjudicated"
    batch: "batch-golden"
    sample_read: 2
    sample_of: 10
`, quoteB) + syntheticDraftEntry("link-001", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", quoteA)
	require.NoError(t, os.WriteFile(draftsPath, []byte(draftsYAML), 0600))

	lawOpts, _, _ := draftLawSeams(t, []lawinput.ProjectedTarget{ptA, ptB}, []lawinput.Target{
		{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"},
		{DocumentKey: "vn:vbpl:2", Anchor: "dieu-7"},
	})
	var out, errout bytes.Buffer
	err = testDraftLinks(context.Background(), draftsPath, &out, &errout, RunOptions{
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
		law:         lawOpts,
	})
	require.NoError(t, err, errout.String())
	require.Empty(t, errout.String())
	requireNoScratchDirs(t, work, "tmp")

	wantEntry1 := fmt.Sprintf(`- id: "link-001"
  kind: "control_law_link"
  target: {key: "vn:vbpl:1", anchor: "dieu-5"}
  claim:
    control: {code: "fw-alpha", version: "v1", citation: "A-2"}
    relation_kind: "related"
  evidence: {quote: %q}
  depends:
    contract: 1
    target:
      number_norm: "09/2020/TT-NHNN"
      text_source: "source_tree"
      text_sha256: %q
      heading_sha256: %q
      ancestors:
        - anchor: "chuong-i"
          heading_sha256: %q
    target_own_sha256: %q
    control_sha256: %q
  reviewed: {date: "2099-11-18", by: "owner", method: "human"}
`, quoteA, knowledge.Hash(ptA.Text), knowledge.Hash(ptA.Heading), knowledge.Hash("Chương I"), knowledge.Hash(ptA.OwnText), wantControlSHA)

	wantEntry2 := fmt.Sprintf(`- id: "link-002"
  kind: "control_law_link"
  target: {key: "vn:vbpl:2", anchor: "dieu-7"}
  claim:
    control: {code: "fw-alpha", version: "v1", citation: "A"}
    relation_kind: "related"
  evidence: {quote: %q}
  depends:
    contract: 1
    target:
      number_norm: "85/2016/ND-CP"
      text_source: "html_transcription"
      text_sha256: %q
      heading_sha256: %q
      ancestors: []
    target_own_sha256: %q
    control_sha256: %q
  reviewed:
    date: "2099-11-19"
    by: "primary"
    method: "model-adjudicated"
    batch: "batch-golden"
    sample_read: 2
    sample_of: 10
`, quoteB, knowledge.Hash(ptB.Text), knowledge.Hash(ptB.Heading), knowledge.Hash(ptB.OwnText), wantControlSHA2)

	require.Equal(t, wantEntry1+wantEntry2, out.String())

	parsed, err := knowledge.Parse("vn", out.Bytes())
	require.NoError(t, err)
	require.Len(t, parsed.ControlLawLinks, 2)
	require.Equal(t, "09/2020/TT-NHNN", parsed.ControlLawLinks[0].TargetDepends.NumberNorm)
	require.Equal(t, "source_tree", parsed.ControlLawLinks[0].TargetDepends.TextSource)
	require.Equal(t, wantControlSHA, parsed.ControlLawLinks[0].ControlSHA256)
	require.Equal(t, knowledge.Hash(ptA.Text), parsed.ControlLawLinks[0].TargetDepends.TextSHA256)
	require.Equal(t, "85/2016/ND-CP", parsed.ControlLawLinks[1].TargetDepends.NumberNorm)
	require.Equal(t, "html_transcription", parsed.ControlLawLinks[1].TargetDepends.TextSource)
	require.Equal(t, wantControlSHA2, parsed.ControlLawLinks[1].ControlSHA256)
	require.Equal(t, knowledge.Hash(ptB.Text), parsed.ControlLawLinks[1].TargetDepends.TextSHA256)
}

func TestDraftLinks_OneValidPlusOneFailing(t *testing.T) {
	quote := "synthetic valid sibling quote text"
	pt1 := baseProjectedTarget("vn:vbpl:1", "dieu-5", "own "+quote, "Article 5", "own "+quote)
	pt2 := baseProjectedTarget("vn:vbpl:2", "dieu-6", "own "+quote, "Article 6", "own "+quote)
	pt2.Ancestors = []lawinput.ProjectedAncestor{{Anchor: "chuong-1", Heading: "SENTINEL_ANCESTOR_HEADING"}}

	for _, tc := range []struct {
		name     string
		badDraft string
		wantLine string
		secret   string
	}{
		{
			name:     "valid plus stale",
			badDraft: syntheticDraftEntry("draft-bad", "vn:vbpl:2", "dieu-6", "fw-alpha", "v1", "A-99", quote),
			wantLine: "draft-bad: stale reason 1",
		},
		{
			name:     "valid plus bad quote",
			badDraft: syntheticDraftEntry("draft-bad", "vn:vbpl:2", "dieu-6", "fw-alpha", "v1", "A-2", "missing sentinel quote phrase"),
			wantLine: "draft-bad: quote is not in target own text",
			secret:   "missing sentinel quote phrase",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			draftsYAML := syntheticDraftEntry("draft-good", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", quote) + tc.badDraft
			draftsPath := filepath.Join(t.TempDir(), "drafts.yaml")
			require.NoError(t, os.WriteFile(draftsPath, []byte(draftsYAML), 0600))

			lawOpts, _, fake := draftLawSeams(t, []lawinput.ProjectedTarget{pt1, pt2}, nil)
			var out, errout bytes.Buffer
			err := testDraftLinks(context.Background(), draftsPath, &out, &errout, RunOptions{
				ParserTable: parse.Default(),
				OCRCapture:  &fakeCapture{},
				LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
				law:         lawOpts,
			})
			require.ErrorIs(t, err, ErrDraftLinksFailed)
			require.Empty(t, out.String())
			require.Equal(t, tc.wantLine+"\n", errout.String())
			require.NotContains(t, errout.String(), "draft-good")
			requireNoLeaks(t, out.String(), errout.String(), err, quote, tc.secret)
			require.Equal(t, 1, fake.closed)
			requireNoScratchDirs(t, work, "tmp")
		})
	}
}

func TestDraftLinks_FailureClasses(t *testing.T) {
	secretQuote := "secret unique failure quote phrase"
	otherQuote := "completely distinct colliding quote"
	childQuote := "secret child only clause text"
	shortQuote := "shortSEC"
	parent := "A"
	controlSHA := fixtureControlSHA(t, "fw-alpha", "v1", "A-2", "control", &parent, []string{"A"}, 2, "Our title")
	basePT := baseProjectedTarget("vn:vbpl:1", "dieu-5", "own "+secretQuote+"\n"+otherQuote+"\n"+childQuote, "Secret Heading", "own "+secretQuote+"\n"+otherQuote)
	basePT.Ancestors = []lawinput.ProjectedAncestor{{Anchor: "chuong-1", Heading: "SENTINEL_ANCESTOR_HEADING"}}

	fullDepends := fmt.Sprintf(`  depends:
    contract: 1
    target:
      number_norm: %q
      text_source: %q
      text_sha256: %q
      heading_sha256: %q
      ancestors:
        - anchor: "chuong-1"
          heading_sha256: %q
    target_own_sha256: %q
    control_sha256: %q
`, basePT.Document.NumberNorm, basePT.Document.TextSource, knowledge.Hash(basePT.Text), knowledge.Hash(basePT.Heading), knowledge.Hash("SENTINEL_ANCESTOR_HEADING"), knowledge.Hash(basePT.OwnText), controlSHA)

	existingLinkWithAnc := fmt.Sprintf(`- id: "link-z-existing"
  kind: control_law_link
  target: { key: "vn:vbpl:1", anchor: "dieu-5" }
  claim: { control: { code: "fw-alpha", version: "v1", citation: "A-2" }, relation_kind: related }
  evidence: { quote: %q }
%s  reviewed: { date: "2099-11-18", by: "owner", method: "human" }
`, secretQuote, fullDepends)

	existingBatchDecision := `- id: "z-dec-batch"
  kind: "review_decision"
  target: { finding: "` + knowledge.Hash("f1") + `" }
  claim: { reason_code: "expected", reason: "synthetic" }
  depends: { fingerprint: "` + knowledge.Hash("fp1") + `", semantics: 1, first_rel: "20990101" }
  reviewed:
    date: "2099-11-18"
    by: "primary"
    method: "model-adjudicated"
    batch: "batch-sentinel-xyz"
    sample_read: 1
    sample_of: 1
`
	existingBatchDecisionBefore := strings.Replace(existingBatchDecision, `"z-dec-batch"`, `"a-dec-batch"`, 1)
	existingBatchDecisionTwo := strings.Replace(existingBatchDecision, "sample_of: 1", "sample_of: 2", 1)

	cases := []struct {
		name          string
		existingYAML  string
		draftYAML     string
		mutatePT      func(*lawinput.ProjectedTarget)
		expectRestore bool
		wantExactLine string
		extraSecrets  []string
	}{
		{
			name:          "absent control",
			draftYAML:     syntheticDraftEntry("draft-absent", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-99", secretQuote),
			expectRestore: true,
			wantExactLine: "draft-absent: stale reason 1",
		},
		{
			name:      "unavailable law baseline",
			draftYAML: syntheticDraftEntry("draft-unavail", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
			mutatePT: func(pt *lawinput.ProjectedTarget) {
				pt.Document.BaselineServed = true
			},
			expectRestore: true,
			wantExactLine: "draft-unavail: stale reason 2",
		},
		{
			name:      "unavailable law absent document",
			draftYAML: syntheticDraftEntry("draft-absent-doc", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
			mutatePT: func(pt *lawinput.ProjectedTarget) {
				pt.Document = lawinput.ProjectedDocument{Present: false}
				pt.Present = false
				pt.Text = ""
				pt.Heading = ""
				pt.Ancestors = []lawinput.ProjectedAncestor{}
				pt.OwnText = ""
			},
			expectRestore: true,
			wantExactLine: "draft-absent-doc: stale reason 2",
		},
		{
			name:      "ambiguous anchor",
			draftYAML: syntheticDraftEntry("draft-ambig", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
			mutatePT: func(pt *lawinput.ProjectedTarget) {
				pt.TargetAmbiguous = true
				pt.AnchorAmbiguous = true
			},
			expectRestore: true,
			wantExactLine: "draft-ambig: stale reason 3",
		},
		{
			name:      "ambiguous own text",
			draftYAML: syntheticDraftEntry("draft-ambig-own", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
			mutatePT: func(pt *lawinput.ProjectedTarget) {
				pt.OwnTextAmbiguous = true
			},
			expectRestore: true,
			wantExactLine: "draft-ambig-own: stale reason 3",
		},
		{
			name:          "quote not in own text",
			draftYAML:     syntheticDraftEntry("draft-bad-quote", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", "absent quote not in provision"),
			expectRestore: true,
			wantExactLine: "draft-bad-quote: quote is not in target own text",
			extraSecrets:  []string{"absent quote not in provision"},
		},
		{
			name:          "quote only in a child",
			draftYAML:     syntheticDraftEntry("draft-child-quote", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", childQuote),
			expectRestore: true,
			wantExactLine: "draft-child-quote: quote is not in target own text",
		},
		{
			name:          "duplicate id with existing non-link entry",
			existingYAML:  syntheticReviewDecisionEntry("dec-001"),
			draftYAML:     syntheticDraftEntry("dec-001", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
			expectRestore: true,
			wantExactLine: "dec-001: duplicate id",
		},
		{
			name:         "duplicate identity in file draft sorts before existing",
			existingYAML: existingLinkWithAnc,
			draftYAML: strings.Replace(
				syntheticDraftEntry("draft-a-dup", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", otherQuote),
				`{ date: "2099-11-18", by: "owner", method: "human" }`,
				`{ date: "2099-11-20", by: "primary", method: "human" }`,
				1,
			),
			expectRestore: true,
			wantExactLine: "draft-a-dup: same identity as an earlier entry",
		},
		{
			name:         "duplicate identity in file draft sorts after existing",
			existingYAML: existingLinkWithAnc,
			draftYAML: strings.Replace(
				syntheticDraftEntry("zz-draft-dup", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", otherQuote),
				`{ date: "2099-11-18", by: "owner", method: "human" }`,
				`{ date: "2099-11-20", by: "coordinator", method: "human" }`,
				1,
			),
			expectRestore: true,
			wantExactLine: "zz-draft-dup: same identity as an earlier entry",
		},
		{
			name: "duplicate within drafts different quote and reviewed",
			draftYAML: syntheticDraftEntry("draft-dup-1", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote) +
				strings.Replace(
					syntheticDraftEntry("draft-dup-2", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", otherQuote),
					`{ date: "2099-11-18", by: "owner", method: "human" }`,
					`{ date: "2099-11-21", by: "primary", method: "human" }`,
					1,
				),
			expectRestore: false,
			wantExactLine: "draft-dup-2: same identity as an earlier entry",
		},
		{
			name:          "depends present full valid block",
			draftYAML:     syntheticDraftEntry("draft-has-dep", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote) + fullDepends,
			expectRestore: false,
			wantExactLine: `draft-has-dep: unknown field "depends"`,
		},
		{
			name:          "unknown field no echo",
			draftYAML:     syntheticDraftEntry("draft-unknown", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote) + "  sentinel_unknown_field: \"sentinel_unknown_val\"\n",
			expectRestore: false,
			wantExactLine: "draft-unknown: unknown field",
		},
		{
			name:          "bad id no echo",
			draftYAML:     syntheticDraftEntry("BAD_SENTINEL_ID", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
			expectRestore: false,
			wantExactLine: "entry 0: invalid id",
		},
		{
			name:          "short quote no echo",
			draftYAML:     syntheticDraftEntry("draft-short", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", shortQuote),
			expectRestore: false,
			wantExactLine: "draft-short.evidence.quote: must have 10 to 200 characters",
			extraSecrets:  []string{shortQuote},
		},
		{
			name:          "wrong kind",
			draftYAML:     strings.Replace(syntheticDraftEntry("draft-wrong-kind", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote), `"control_law_link"`, `"provision_effect"`, 1),
			expectRestore: false,
			wantExactLine: "draft-wrong-kind: kind must be control_law_link",
		},
		{
			name:          "mixed countries",
			draftYAML:     syntheticDraftEntry("draft-vn", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote) + syntheticDraftEntry("draft-sg", "sg:act:1", "dieu-5", "fw-alpha", "v1", "A", secretQuote),
			expectRestore: false,
			wantExactLine: "drafts must belong to one country",
		},
		{
			name:         "merged batch disagrees on sample numbers",
			existingYAML: existingBatchDecision,
			draftYAML: strings.Replace(
				syntheticDraftEntry("a-draft-batch", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
				`{ date: "2099-11-18", by: "owner", method: "human" }`,
				`{ date: "2099-11-18", by: "primary", method: "model-adjudicated", batch: "batch-sentinel-xyz", sample_read: 2, sample_of: 10 }`,
				1,
			),
			expectRestore: true,
			wantExactLine: "a-draft-batch.reviewed.batch: disagrees on its sample numbers",
		},
		{
			name:         "merged batch exceeds sample_of",
			existingYAML: existingBatchDecision,
			draftYAML: strings.Replace(
				syntheticDraftEntry("a-draft-batch-cap", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
				`{ date: "2099-11-18", by: "owner", method: "human" }`,
				`{ date: "2099-11-18", by: "primary", method: "model-adjudicated", batch: "batch-sentinel-xyz", sample_read: 1, sample_of: 1 }`,
				1,
			),
			expectRestore: true,
			wantExactLine: "a-draft-batch-cap.reviewed.batch: has more entries than sample_of",
		},
		{
			name:         "merged batch disagrees draft sorts after existing",
			existingYAML: existingBatchDecisionBefore,
			draftYAML: strings.Replace(
				syntheticDraftEntry("z-draft-batch", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
				`{ date: "2099-11-18", by: "owner", method: "human" }`,
				`{ date: "2099-11-18", by: "primary", method: "model-adjudicated", batch: "batch-sentinel-xyz", sample_read: 2, sample_of: 10 }`,
				1,
			),
			expectRestore: true,
			wantExactLine: "z-draft-batch.reviewed.batch: disagrees on its sample numbers",
		},
		{
			name:         "merged batch exceeds sample_of draft sorts after existing",
			existingYAML: existingBatchDecisionBefore,
			draftYAML: strings.Replace(
				syntheticDraftEntry("z-draft-batch-cap", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
				`{ date: "2099-11-18", by: "owner", method: "human" }`,
				`{ date: "2099-11-18", by: "primary", method: "model-adjudicated", batch: "batch-sentinel-xyz", sample_read: 1, sample_of: 1 }`,
				1,
			),
			expectRestore: true,
			wantExactLine: "z-draft-batch-cap.reviewed.batch: has more entries than sample_of",
		},
		{
			name:         "merged batch overflow names only drafts beyond sample_of",
			existingYAML: existingBatchDecisionTwo,
			draftYAML: strings.Replace(
				syntheticDraftEntry("a-draft-1", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", secretQuote),
				`{ date: "2099-11-18", by: "owner", method: "human" }`,
				`{ date: "2099-11-18", by: "primary", method: "model-adjudicated", batch: "batch-sentinel-xyz", sample_read: 1, sample_of: 2 }`,
				1,
			) + strings.Replace(
				syntheticDraftEntry("a-draft-2", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A", secretQuote),
				`{ date: "2099-11-18", by: "owner", method: "human" }`,
				`{ date: "2099-11-18", by: "primary", method: "model-adjudicated", batch: "batch-sentinel-xyz", sample_read: 1, sample_of: 2 }`,
				1,
			),
			expectRestore: true,
			wantExactLine: "a-draft-2.reviewed.batch: has more entries than sample_of",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			if tc.existingYAML != "" {
				require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(tc.existingYAML), 0600))
			}
			draftsPath := filepath.Join(t.TempDir(), "drafts.yaml")
			require.NoError(t, os.WriteFile(draftsPath, []byte(tc.draftYAML), 0600))

			servedPT := basePT
			if tc.mutatePT != nil {
				tc.mutatePT(&servedPT)
			}
			lawOpts, counts, fake := draftLawSeams(t, []lawinput.ProjectedTarget{servedPT}, nil)
			if !tc.expectRestore {
				lawOpts = refusingLawSeams(counts)
			}
			opts := RunOptions{
				ParserTable: parse.Default(),
				OCRCapture:  &fakeCapture{},
				LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
				law:         lawOpts,
			}

			var out, errout bytes.Buffer
			err := testDraftLinks(context.Background(), draftsPath, &out, &errout, opts)
			require.ErrorIs(t, err, ErrDraftLinksFailed)
			require.Empty(t, out.String())
			require.Equal(t, tc.wantExactLine+"\n", errout.String())
			secrets := append([]string{secretQuote, otherQuote, childQuote, "Secret Heading"}, tc.extraSecrets...)
			requireNoLeaks(t, out.String(), errout.String(), err, secrets...)
			if tc.expectRestore {
				require.Equal(t, 1, counts.verify)
				require.Equal(t, 1, counts.restore)
				require.Equal(t, 1, fake.closed)
				requireNoScratchDirs(t, work, "tmp")
			} else {
				require.Zero(t, counts.verify)
				require.Zero(t, counts.restore)
				requireNoScratchDirs(t, work)
			}
		})
	}
}

func TestDraftLinks_MultipleFailingDraftsOneLineEach(t *testing.T) {
	work := fixture(t)
	quote := "synthetic multi failure quote"
	badQuote := "not present in own text sentinel"
	pt := baseProjectedTarget("vn:vbpl:1", "dieu-5", "own "+quote, "Secret Heading", "own "+quote)
	pt.Ancestors = []lawinput.ProjectedAncestor{{Anchor: "chuong-1", Heading: "SENTINEL_ANCESTOR_HEADING"}}
	draftsYAML := syntheticDraftEntry("draft-no-ctrl", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-99", quote) +
		syntheticDraftEntry("draft-bad-quote", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", badQuote)
	draftsPath := filepath.Join(t.TempDir(), "drafts.yaml")
	require.NoError(t, os.WriteFile(draftsPath, []byte(draftsYAML), 0600))

	lawOpts, _, fake := draftLawSeams(t, []lawinput.ProjectedTarget{pt}, nil)
	var out, errout bytes.Buffer
	err := testDraftLinks(context.Background(), draftsPath, &out, &errout, RunOptions{
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
		law:         lawOpts,
	})
	require.ErrorIs(t, err, ErrDraftLinksFailed)
	require.Empty(t, out.String())
	require.Equal(t, "draft-bad-quote: quote is not in target own text\ndraft-no-ctrl: stale reason 1\n", errout.String())
	requireNoLeaks(t, out.String(), errout.String(), err, quote, badQuote, "Secret Heading")
	require.Equal(t, 1, fake.closed)
	requireNoScratchDirs(t, work, "tmp")
}

func TestDraftLinks_EmptyFileBeforeStaging(t *testing.T) {
	for _, tc := range []struct {
		name         string
		draftContent string
		existingYAML string
	}{
		{"empty file with existing links and no selection", "", syntheticControlLawEntry("link-1", "vn", "vn:vbpl:1", "dieu-5", "A-2", "synthetic existing quote")},
		{"empty list with invalid knowledge file", "[]\n", "not: [valid yaml\n"},
		{"comments only", "# nothing to draft\n", syntheticReviewDecisionEntry("dec-001")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(tc.existingYAML), 0600))
			draftsPath := filepath.Join(t.TempDir(), "empty.yaml")
			require.NoError(t, os.WriteFile(draftsPath, []byte(tc.draftContent), 0600))

			var counts lawSeamCounters
			var out, errout bytes.Buffer
			err := testDraftLinks(context.Background(), draftsPath, &out, &errout, RunOptions{
				ParserTable: parse.Default(),
				OCRCapture:  &fakeCapture{},
				law:         refusingLawSeams(&counts),
			})
			require.NoError(t, err)
			require.Empty(t, out.String())
			require.Empty(t, errout.String())
			require.Zero(t, counts.verify)
			require.Zero(t, counts.restore)
			require.Zero(t, counts.sig)
			requireNoScratchDirs(t, work)
		})
	}
}

func TestDraftLinks_CrossCountryClashMissingTargetAndMergedLimit(t *testing.T) {
	controls, err := linkcheck.NewControls(
		[]linkcheck.ArtifactControl{
			{Code: "fw-alpha", Version: "v1", Citation: "A", Kind: "group", Ordinal: 0, Status: "active", Title: "Our title"},
		},
		[]linkcheck.VersionKey{{Code: "fw-alpha", Version: "v1"}},
	)
	require.NoError(t, err)
	quote := "synthetic unit evaluate quote"
	pt := baseProjectedTarget("vn:vbpl:1", "dieu-5", "own "+quote, "Article 5", "own "+quote)
	draft := knowledge.ControlLawLink{
		ID:           "shared-entry-id",
		Control:      knowledge.ControlKey{Code: "fw-alpha", Version: "v1", Citation: "A"},
		TargetKey:    "vn:vbpl:1",
		TargetAnchor: "dieu-5",
		RelationKind: "related",
		Quote:        quote,
		Reviewed:     knowledge.Reviewed{Date: "2099-11-18", By: "owner", Method: "human"},
	}

	t.Run("cross country id clash names draft id", func(t *testing.T) {
		loaded := frozenLawInputs{
			indexed: controls,
			files: map[string]knowledge.File{
				"vn": {},
				"zz": {Decisions: []knowledge.ReviewDecision{{ID: "shared-entry-id"}}},
			},
			rawKnowledge: map[string][]byte{
				"vn": []byte("[]\n"),
			},
			projections: map[string]lawinput.Projection{
				"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{pt}},
				"zz": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{}},
			},
		}
		_, lines, evalErr := evaluateDrafts("vn", []knowledge.ControlLawLink{draft}, loaded)
		require.NoError(t, evalErr)
		require.Equal(t, []string{"shared-entry-id: duplicate id"}, lines)
	})

	t.Run("missing projected law target", func(t *testing.T) {
		loaded := frozenLawInputs{
			indexed:      controls,
			files:        map[string]knowledge.File{"vn": {}},
			rawKnowledge: map[string][]byte{"vn": []byte("[]\n")},
			projections:  map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{}}},
		}
		_, _, evalErr := evaluateDrafts("vn", []knowledge.ControlLawLink{draft}, loaded)
		require.ErrorContains(t, evalErr, "shared-entry-id: missing projected law target")
		requireNoLeaks(t, "", "", evalErr, quote, "vn:vbpl:1", "dieu-5")
	})

	t.Run("merged file exceeds entry count limit", func(t *testing.T) {
		var existing strings.Builder
		for i := range knowledge.MaxEntries {
			fmt.Fprintf(&existing, "- id: \"e-%05d\"\n", i)
		}
		loaded := frozenLawInputs{
			indexed:      controls,
			files:        map[string]knowledge.File{"vn": {}},
			rawKnowledge: map[string][]byte{"vn": []byte(existing.String())},
			projections:  map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{pt}}},
		}
		_, lines, evalErr := evaluateDrafts("vn", []knowledge.ControlLawLink{draft}, loaded)
		require.NoError(t, evalErr)
		require.Equal(t, []string{fmt.Sprintf("file has more than %d entries", knowledge.MaxEntries)}, lines)
	})

	t.Run("merged file exceeds real byte limit with comments", func(t *testing.T) {
		padding := strings.Repeat("# comment padding line for real byte limit check\n", (knowledge.MaxFileBytes/49)+1)
		existing := padding[:knowledge.MaxFileBytes-100] + "\n[]\n"
		loaded := frozenLawInputs{
			indexed:      controls,
			files:        map[string]knowledge.File{"vn": {}},
			rawKnowledge: map[string][]byte{"vn": []byte(existing)},
			projections:  map[string]lawinput.Projection{"vn": {Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{pt}}},
		}
		_, lines, evalErr := evaluateDrafts("vn", []knowledge.ControlLawLink{draft}, loaded)
		require.NoError(t, evalErr)
		require.Equal(t, []string{"file exceeds 8 MiB"}, lines)
	})

	t.Run("fallback fail-closed line on unattributed merged parse problem", func(t *testing.T) {
		failures := make([]string, 1)
		var fileFailures []string
		attributeMergedProblem(
			"other-entry: batch \"batch-sentinel-xyz\" has more entries than sample_of",
			[]knowledge.ControlLawLink{draft},
			map[string]int{draft.ID: 0},
			map[draftClaimIdentity]int{claimOf(draft): 0},
			map[string][]int{},
			existingKnowledgeIndex{sameCountryBatchByID: map[string]string{"other-entry": "batch-sentinel-xyz"}},
			failures,
			&fileFailures,
		)
		require.Empty(t, failures[0])
		require.Equal(t, []string{"merged knowledge validation failed"}, fileFailures)
		requireNoLeaks(t, "", strings.Join(fileFailures, "\n"), nil)
	})
}

func TestDraftLinks_ScratchRemovalFailureLeavesStdoutEmpty(t *testing.T) {
	work := fixture(t)
	quote := "synthetic scratch removal failure quote"
	pt := baseProjectedTarget("vn:vbpl:1", "dieu-5", "full "+quote, "Điều 5", "own "+quote)
	draftsPath := filepath.Join(t.TempDir(), "drafts.yaml")
	require.NoError(t, os.WriteFile(draftsPath, []byte(syntheticDraftEntry("link-rm", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", quote)), 0600))

	lawOpts, _, fake := draftLawSeams(t, []lawinput.ProjectedTarget{pt}, nil)
	var out, errout bytes.Buffer
	err := testDraftLinks(context.Background(), draftsPath, &out, &errout, RunOptions{
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
		law:         lawOpts,
		removeScratch: func(path string) error {
			_ = removeTemp(path)
			return errors.New("injected scratch removal failure")
		},
	})
	require.ErrorContains(t, err, "injected scratch removal failure")
	require.Empty(t, out.String())
	require.Empty(t, errout.String())
	require.Equal(t, 1, fake.closed)
	requireNoScratchDirs(t, work, "tmp")
}

func TestDraftLinks_NoExistingKnowledgeFileAndMissingSelection(t *testing.T) {
	t.Run("succeeds without existing vn-knowledge.yaml", func(t *testing.T) {
		work := fixture(t)
		quote := "synthetic first link without knowledge file"
		pt := baseProjectedTarget("vn:vbpl:1", "dieu-5", "full "+quote, "Điều 5", "own "+quote)
		draftsPath := filepath.Join(t.TempDir(), "drafts.yaml")
		require.NoError(t, os.WriteFile(draftsPath, []byte(syntheticDraftEntry("link-first", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", quote)), 0600))

		lawOpts, counts, fake := draftLawSeams(t, []lawinput.ProjectedTarget{pt}, []lawinput.Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}})
		var out, errout bytes.Buffer
		err := testDraftLinks(context.Background(), draftsPath, &out, &errout, RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
			law:         lawOpts,
		})
		require.NoError(t, err, errout.String())
		require.Empty(t, errout.String())
		require.Equal(t, 1, counts.verify)
		require.Equal(t, 1, counts.restore)
		require.Equal(t, 1, fake.closed)
		requireNoScratchDirs(t, work, "tmp")

		_, statErr := os.Stat("sources/vn-knowledge.yaml")
		require.True(t, os.IsNotExist(statErr))

		parsed, parseErr := knowledge.Parse("vn", out.Bytes())
		require.NoError(t, parseErr)
		require.Len(t, parsed.ControlLawLinks, 1)
		require.Equal(t, "link-first", parsed.ControlLawLinks[0].ID)
	})

	t.Run("missing law release selection fails with empty stdout", func(t *testing.T) {
		work := fixture(t)
		quote := "synthetic missing selection quote"
		draftsPath := filepath.Join(t.TempDir(), "drafts.yaml")
		require.NoError(t, os.WriteFile(draftsPath, []byte(syntheticDraftEntry("link-miss", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", quote)), 0600))

		var counts lawSeamCounters
		var out, errout bytes.Buffer
		err := testDraftLinks(context.Background(), draftsPath, &out, &errout, RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			law:         refusingLawSeams(&counts),
		})
		require.ErrorContains(t, err, "missing law release selection for country vn")
		require.Empty(t, out.String())
		require.Empty(t, errout.String())
		requireNoLeaks(t, out.String(), errout.String(), err, quote)
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		requireNoScratchDirs(t, work, "tmp")
	})
}

func TestDraftLinks_CancellationCleansScratch(t *testing.T) {
	work := fixture(t)
	quote := "synthetic cancel quote text"
	draftsPath := filepath.Join(t.TempDir(), "drafts.yaml")
	require.NoError(t, os.WriteFile(draftsPath, []byte(syntheticDraftEntry("draft-cancel", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", quote)), 0600))

	manifestBytes := []byte(`{"country":"vn","rel":"20990101","synthetic":"manifest"}`)
	bundleBytes := []byte(`{"synthetic":"bundle"}`)
	fake := syntheticLawRelease("vn", "20990101", manifestBytes, bundleBytes)
	ctx, cancel := context.WithCancel(context.Background())
	var counts lawSeamCounters
	lawOpts := refusingLawSeams(&counts)
	lawOpts.verify = func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
		counts.verify++
		return fake, nil
	}
	lawOpts.restore = func(restoreCtx context.Context, _ verifiedLawInput, _ []lawinput.Target, _ lawinput.RestoreConfig) (lawinput.Result, error) {
		counts.restore++
		cancel()
		return lawinput.Result{}, restoreCtx.Err()
	}

	var out, errout bytes.Buffer
	err := testDraftLinks(ctx, draftsPath, &out, &errout, RunOptions{
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
		law:         lawOpts,
	})
	require.ErrorContains(t, err, "restore law release vn")
	require.Empty(t, out.String())
	require.Empty(t, errout.String())
	requireNoLeaks(t, out.String(), errout.String(), err, quote)
	require.Equal(t, 1, fake.closed)
	requireNoScratchDirs(t, work, "tmp")
}
