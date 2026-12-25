package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/frameworks/linkcheck"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

func requireNoScratchDirs(t *testing.T, work string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(work)
	if errors.Is(err, os.ErrNotExist) {
		require.Empty(t, want)
		return
	}
	require.NoError(t, err)
	got := make([]string, len(entries))
	for i, entry := range entries {
		got[i] = entry.Name()
	}
	slices.Sort(got)
	if want == nil {
		want = []string{}
	}
	slices.Sort(want)
	require.Equal(t, want, got)
}

type failingWriter struct {
	err error
}

func (f failingWriter) Write([]byte) (int, error) {
	return 0, f.err
}

func fixtureControlSHA(t *testing.T, code, version, citation, kind string, parent *string, path []string, ordinal int, title string) string {
	t.Helper()
	var parentKey *knowledge.ControlKey
	if parent != nil {
		parentKey = &knowledge.ControlKey{Code: code, Version: version, Citation: *parent}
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

func matchingLawEntryYAML(id, docKey, anchor, code, version, citation, quote string, pt lawinput.ProjectedTarget, controlSHA string) string {
	return fmt.Sprintf(`- id: %q
  kind: control_law_link
  target: { key: %q, anchor: %q }
  claim: { control: { code: %q, version: %q, citation: %q }, relation_kind: related }
  evidence: { quote: %q }
  depends:
    contract: 1
    target:
      number_norm: %q
      text_source: %q
      text_sha256: %q
      heading_sha256: %q
      ancestors: []
    target_own_sha256: %q
    control_sha256: %q
  reviewed: { date: "2099-11-18", by: "owner", method: "human" }
`, id, docKey, anchor, code, version, citation, quote,
		pt.Document.NumberNorm, pt.Document.TextSource,
		knowledge.Hash(pt.Text), knowledge.Hash(pt.Heading),
		knowledge.Hash(pt.OwnText), controlSHA)
}

func baseProjectedTarget(docKey, anchor, text, heading, ownText string) lawinput.ProjectedTarget {
	return lawinput.ProjectedTarget{
		DocumentKey: docKey,
		Anchor:      anchor,
		Document: lawinput.ProjectedDocument{
			Present:      true,
			NumberNorm:   "1/2099/ND-CP",
			TextSource:   "source_tree",
			TextComplete: true,
			StatusClass:  "in_force",
			StatusBasis:  "source_status",
			IsCurrent:    true,
		},
		Present:   true,
		Text:      text,
		Heading:   heading,
		Ancestors: []lawinput.ProjectedAncestor{},
		OwnText:   ownText,
	}
}

func TestCheckLinks_NoEntries(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{"no knowledge file", ""},
		{"empty knowledge file", "[]\n"},
		{"non-link entries only", syntheticReviewDecisionEntry("dec-001")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			if tc.content != "" {
				require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(tc.content), 0600))
			}
			var counts lawSeamCounters
			opts := RunOptions{
				ParserTable: parse.Default(),
				OCRCapture:  &fakeCapture{},
				law:         refusingLawSeams(&counts),
			}
			var out bytes.Buffer
			err := testCheckLinks(context.Background(), &out, opts)
			require.NoError(t, err)
			require.Equal(t, "{\"law_releases\":[],\"records\":[]}\n", out.String())
			require.Zero(t, counts.verify)
			require.Zero(t, counts.restore)
			require.Zero(t, counts.sig)
			requireNoScratchDirs(t, work, "tmp")
		})
	}
}

func TestCheckLinks_OneAdmittedEntry(t *testing.T) {
	work := fixture(t)
	quote := "synthetic unique admitted quote phrase"
	pt := baseProjectedTarget("vn:vbpl:1", "dieu-5", "full text with "+quote+" inside", "Article 5", "own text with "+quote+" inside")
	parent := "A"
	controlSHA := fixtureControlSHA(t, "fw-alpha", "v1", "A-2", "control", &parent, []string{"A"}, 2, "Our title")
	knowledgeBytes := []byte(matchingLawEntryYAML("link-001", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", quote, pt, controlSHA))
	require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", knowledgeBytes, 0600))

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
	lawOpts.restore = func(_ context.Context, verified verifiedLawInput, targets []lawinput.Target, _ lawinput.RestoreConfig) (lawinput.Result, error) {
		counts.restore++
		require.Same(t, fake, verified)
		require.Equal(t, []lawinput.Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}}, targets)
		return lawinput.Result{
			Release:       fake.release,
			ManifestBytes: bytes.Clone(manifestBytes),
			BundleBytes:   bytes.Clone(bundleBytes),
			Projection:    lawinput.Projection{Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{pt}},
		}, nil
	}
	opts := RunOptions{
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
		law:         lawOpts,
	}

	var out bytes.Buffer
	err := testCheckLinks(context.Background(), &out, opts)
	require.NoError(t, err)
	require.Equal(t, 1, counts.verify)
	require.Equal(t, 1, counts.restore)
	require.Zero(t, counts.sig)
	require.Equal(t, 1, fake.closed)
	requireNoScratchDirs(t, work, "tmp")

	want := fmt.Sprintf(
		`{"law_releases":[{"country":"vn","rel":"20990101","sequence":7,"manifest_sha256":%q,"dump_sha256":%q,"knowledge_sha256":%q}],"records":[{"id":"link-001","kind":"control_law_link","target_key":"vn:vbpl:1","outcome":"applied"}]}`+"\n",
		digest(manifestBytes), fake.release.DumpSHA256, digest(knowledgeBytes),
	)
	require.Equal(t, want, out.String())
	for _, secret := range []string{quote, "Our title", "publisher private title", "private body"} {
		require.NotContains(t, out.String(), secret)
	}
}

func TestCheckLinks_StaleReasons(t *testing.T) {
	parent := "A"
	matchingSHA := fixtureControlSHA(t, "fw-alpha", "v1", "A-2", "control", &parent, []string{"A"}, 2, "Our title")
	quote := "synthetic stale test quote phrase"

	cases := []struct {
		name       string
		citation   string
		controlSHA string
		mutatePT   func(*lawinput.ProjectedTarget)
		wantReason string
	}{
		{
			name:       "absent control",
			citation:   "A-99",
			controlSHA: matchingSHA,
			wantReason: "1",
		},
		{
			name:       "unavailable law",
			citation:   "A-2",
			controlSHA: matchingSHA,
			mutatePT: func(pt *lawinput.ProjectedTarget) {
				pt.Document.BaselineServed = true
			},
			wantReason: "2",
		},
		{
			name:       "ambiguous anchor",
			citation:   "A-2",
			controlSHA: matchingSHA,
			mutatePT: func(pt *lawinput.ProjectedTarget) {
				pt.TargetAmbiguous = true
				pt.AnchorAmbiguous = true
			},
			wantReason: "3",
		},
		{
			name:       "ambiguous own text reconstruction",
			citation:   "A-2",
			controlSHA: matchingSHA,
			mutatePT: func(pt *lawinput.ProjectedTarget) {
				pt.OwnTextAmbiguous = true
			},
			wantReason: "3",
		},
		{
			name:       "changed control dependency",
			citation:   "A-2",
			controlSHA: "sha256:" + strings.Repeat("9", 64),
			wantReason: "4",
		},
		{
			name:       "changed law dependency",
			citation:   "A-2",
			controlSHA: matchingSHA,
			mutatePT: func(pt *lawinput.ProjectedTarget) {
				pt.Heading = "Changed Heading"
			},
			wantReason: "4",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			basePT := baseProjectedTarget("vn:vbpl:1", "dieu-5", "full "+quote, "Article 5", "own "+quote)
			knowledgeBytes := []byte(matchingLawEntryYAML("link-stale", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", tc.citation, quote, basePT, tc.controlSHA))
			require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", knowledgeBytes, 0600))

			servedPT := basePT
			if tc.mutatePT != nil {
				tc.mutatePT(&servedPT)
			}
			manifestBytes := []byte(`{"country":"vn","rel":"20990101","synthetic":"manifest"}`)
			bundleBytes := []byte(`{"synthetic":"bundle"}`)
			fake := syntheticLawRelease("vn", "20990101", manifestBytes, bundleBytes)
			var counts lawSeamCounters
			lawOpts := refusingLawSeams(&counts)
			lawOpts.verify = func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
				counts.verify++
				return fake, nil
			}
			lawOpts.restore = func(context.Context, verifiedLawInput, []lawinput.Target, lawinput.RestoreConfig) (lawinput.Result, error) {
				counts.restore++
				return lawinput.Result{
					Release:       fake.release,
					ManifestBytes: bytes.Clone(manifestBytes),
					BundleBytes:   bytes.Clone(bundleBytes),
					Projection:    lawinput.Projection{Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{servedPT}},
				}, nil
			}
			opts := RunOptions{
				ParserTable: parse.Default(),
				OCRCapture:  &fakeCapture{},
				LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
				law:         lawOpts,
			}

			var out bytes.Buffer
			err := testCheckLinks(context.Background(), &out, opts)
			require.ErrorIs(t, err, ErrLinksStale)
			require.Equal(t, 1, counts.verify)
			require.Equal(t, 1, counts.restore)
			require.Zero(t, counts.sig)
			require.Equal(t, 1, fake.closed)
			requireNoScratchDirs(t, work, "tmp")

			var got CheckLinksReport
			require.NoError(t, json.Unmarshal(out.Bytes(), &got))
			require.Len(t, got.LawReleases, 1)
			require.Equal(t, []knowledge.Record{{
				ID:        "link-stale",
				Kind:      "control_law_link",
				TargetKey: "vn:vbpl:1",
				Outcome:   knowledge.OutcomeStale,
				Reason:    tc.wantReason,
			}}, got.Records)
			for _, secret := range []string{quote, "Our title", "publisher private title", "Changed Heading"} {
				require.NotContains(t, out.String(), secret)
				require.NotContains(t, err.Error(), secret)
			}
		})
	}
}

func TestCheckLinks_ValidationErrors(t *testing.T) {
	t.Run("invalid quote with matching inputs", func(t *testing.T) {
		work := fixture(t)
		quote := "secret quote absent from own text"
		pt := baseProjectedTarget("vn:vbpl:1", "dieu-5", "full synthetic text", "Article 5", "own synthetic text without match")
		parent := "A"
		controlSHA := fixtureControlSHA(t, "fw-alpha", "v1", "A-2", "control", &parent, []string{"A"}, 2, "Our title")
		knowledgeBytes := []byte(matchingLawEntryYAML("link-bad-quote", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", quote, pt, controlSHA))
		require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", knowledgeBytes, 0600))

		manifestBytes := []byte(`{"country":"vn","rel":"20990101","synthetic":"manifest"}`)
		bundleBytes := []byte(`{"synthetic":"bundle"}`)
		fake := syntheticLawRelease("vn", "20990101", manifestBytes, bundleBytes)
		var counts lawSeamCounters
		lawOpts := refusingLawSeams(&counts)
		lawOpts.verify = func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
			counts.verify++
			return fake, nil
		}
		lawOpts.restore = func(context.Context, verifiedLawInput, []lawinput.Target, lawinput.RestoreConfig) (lawinput.Result, error) {
			counts.restore++
			return lawinput.Result{
				Release:       fake.release,
				ManifestBytes: bytes.Clone(manifestBytes),
				BundleBytes:   bytes.Clone(bundleBytes),
				Projection:    lawinput.Projection{Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{pt}},
			}, nil
		}
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
			law:         lawOpts,
		}

		var out bytes.Buffer
		err := testCheckLinks(context.Background(), &out, opts)
		require.ErrorContains(t, err, "validate control-law links")
		require.Empty(t, out.String())
		require.Equal(t, 1, counts.verify)
		require.Equal(t, 1, counts.restore)
		require.Zero(t, counts.sig)
		require.Equal(t, 1, fake.closed)
		requireNoScratchDirs(t, work, "tmp")
		for _, secret := range []string{quote, "Our title", "publisher private title", "own synthetic text"} {
			require.NotContains(t, err.Error(), secret)
		}
	})

	t.Run("duplicate claim", func(t *testing.T) {
		work := fixture(t)
		quote := "secret duplicate claim quote text"
		pt := baseProjectedTarget("vn:vbpl:1", "dieu-5", "full "+quote, "Article 5", "own "+quote)
		parent := "A"
		controlSHA := fixtureControlSHA(t, "fw-alpha", "v1", "A-2", "control", &parent, []string{"A"}, 2, "Our title")
		content := matchingLawEntryYAML("link-dup-1", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", quote, pt, controlSHA) +
			matchingLawEntryYAML("link-dup-2", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", "A-2", quote, pt, controlSHA)
		require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(content), 0600))

		var counts lawSeamCounters
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
			law:         refusingLawSeams(&counts),
		}

		var out bytes.Buffer
		err := testCheckLinks(context.Background(), &out, opts)
		require.ErrorContains(t, err, "parse knowledge vn")
		require.Empty(t, out.String())
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
		requireNoScratchDirs(t, work, "tmp")
		for _, secret := range []string{quote, "Our title", "publisher private title"} {
			require.NotContains(t, err.Error(), secret)
		}
	})
}

func TestCheckLinks_SelectionRefusals(t *testing.T) {
	t.Run("missing selection", func(t *testing.T) {
		work := fixture(t)
		require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(syntheticControlLawEntry("link-1", "vn", "vn:vbpl:1", "dieu-5", "A-2", "synthetic exact quote text")), 0600))
		var counts lawSeamCounters
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			law:         refusingLawSeams(&counts),
		}
		var out bytes.Buffer
		err := testCheckLinks(context.Background(), &out, opts)
		require.ErrorContains(t, err, "missing law release selection for country vn")
		require.Empty(t, out.String())
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
		requireNoScratchDirs(t, work, "tmp")
	})

	t.Run("selection for country without entries", func(t *testing.T) {
		work := fixture(t)
		var counts lawSeamCounters
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
			law:         refusingLawSeams(&counts),
		}
		var out bytes.Buffer
		err := testCheckLinks(context.Background(), &out, opts)
		require.ErrorContains(t, err, "extra law release selection for country vn")
		require.Empty(t, out.String())
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
		requireNoScratchDirs(t, work, "tmp")
	})
}

func TestCheckLinks_CancellationDuringRestoreCleansScratch(t *testing.T) {
	work := fixture(t)
	require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(syntheticControlLawEntry("link-1", "vn", "vn:vbpl:1", "dieu-5", "A-2", "synthetic exact quote text")), 0600))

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
	opts := RunOptions{
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
		law:         lawOpts,
	}

	var out bytes.Buffer
	err := testCheckLinks(ctx, &out, opts)
	require.ErrorContains(t, err, "restore law release vn")
	require.Empty(t, out.String())
	require.Equal(t, 1, counts.verify)
	require.Equal(t, 1, counts.restore)
	require.Zero(t, counts.sig)
	require.Equal(t, 1, fake.closed)
	requireNoScratchDirs(t, work, "tmp")
}

func TestCheckLinks_StdoutWriteError(t *testing.T) {
	parent := "A"
	controlSHA := fixtureControlSHA(t, "fw-alpha", "v1", "A-2", "control", &parent, []string{"A"}, 2, "Our title")
	quote := "synthetic stdout write error quote phrase"

	for _, tc := range []struct {
		name     string
		citation string
	}{
		{"admitted", "A-2"},
		{"stale", "A-99"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			pt := baseProjectedTarget("vn:vbpl:1", "dieu-5", "full "+quote, "Article 5", "own "+quote)
			knowledgeBytes := []byte(matchingLawEntryYAML("link-write-err", "vn:vbpl:1", "dieu-5", "fw-alpha", "v1", tc.citation, quote, pt, controlSHA))
			require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", knowledgeBytes, 0600))

			manifestBytes := []byte(`{"country":"vn","rel":"20990101","synthetic":"manifest"}`)
			bundleBytes := []byte(`{"synthetic":"bundle"}`)
			fake := syntheticLawRelease("vn", "20990101", manifestBytes, bundleBytes)
			var counts lawSeamCounters
			lawOpts := refusingLawSeams(&counts)
			lawOpts.verify = func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
				counts.verify++
				return fake, nil
			}
			lawOpts.restore = func(context.Context, verifiedLawInput, []lawinput.Target, lawinput.RestoreConfig) (lawinput.Result, error) {
				counts.restore++
				return lawinput.Result{
					Release:       fake.release,
					ManifestBytes: bytes.Clone(manifestBytes),
					BundleBytes:   bytes.Clone(bundleBytes),
					Projection:    lawinput.Projection{Version: lawinput.ProjectionVersion, Targets: []lawinput.ProjectedTarget{pt}},
				}, nil
			}
			opts := RunOptions{
				ParserTable: parse.Default(),
				OCRCapture:  &fakeCapture{},
				LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
				law:         lawOpts,
			}

			err := testCheckLinks(context.Background(), failingWriter{err: errors.New("secret write failure")}, opts)
			require.ErrorContains(t, err, "write link check report")
			require.NotErrorIs(t, err, ErrLinksStale)
			require.NotContains(t, err.Error(), "secret write failure")
			require.Equal(t, 1, counts.verify)
			require.Equal(t, 1, counts.restore)
			require.Zero(t, counts.sig)
			require.Equal(t, 1, fake.closed)
			requireNoScratchDirs(t, work, "tmp")
		})
	}
}

func TestCheckLinks_SkipsStagedPredecessorWhileBuildStillVerifies(t *testing.T) {
	work := fixture(t)
	source, _, err := prepare()
	require.NoError(t, err)
	stagePredecessor(t, source, work, "20990101")

	predCalls := 0
	var lawCounts lawSeamCounters
	opts := RunOptions{
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		verifyPredecessor: func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			predCalls++
			return nil, errors.New("predecessor verifier reached")
		},
		law: refusingLawSeams(&lawCounts),
	}

	var out bytes.Buffer
	require.NoError(t, testCheckLinks(context.Background(), &out, opts))
	require.Equal(t, "{\"law_releases\":[],\"records\":[]}\n", out.String())
	require.Zero(t, predCalls)
	requireNoScratchDirs(t, work, "release-inputs", "tmp")

	base := filepath.Join(work, "20990102")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "build", WorkDir: work, Rel: "20990102"}, source, &bytes.Buffer{}, nil, nil, opts)
	require.ErrorContains(t, err, "verify previous release")
	require.Equal(t, 1, predCalls)
}

func TestLinkCheckControls_MatchesLoaderLineageAndTitle(t *testing.T) {
	str := func(s string) *string { return &s }
	versions := []registry.Framework{
		{Code: "fw-alpha", Version: "v1", Access: "licensed"},
		{Code: "fw-alpha", Version: "v2", Access: "licensed", Amends: "v1"},
		{Code: "fw-beta", Version: "v1", Access: "free"},
		{Code: "fw-empty", Version: "v1", Access: "free"},
	}

	cases := []struct {
		name     string
		controls []Control
		wantErr  string
		check    func(t *testing.T, got []linkcheck.ArtifactControl, vers []linkcheck.VersionKey)
	}{
		{
			name: "supersedes and amends and titles match loader",
			controls: []Control{
				{Code: "fw-alpha", Version: "v1", Citation: "C-1", Kind: "clause", Ordinal: 0, Status: "active", Title: str("Approved C-1")},
				{Code: "fw-alpha", Version: "v1", Citation: "C-2", Kind: "clause", Ordinal: 1, Status: "active", Title: nil, Supersedes: str("C-1")},
				{Code: "fw-alpha", Version: "v2", Citation: "C-1", Kind: "amendment", Ordinal: 0, Status: "active", Title: str("Approved Amendment"), Amends: str("C-1")},
				{Code: "fw-beta", Version: "v1", Citation: "B-1", Kind: "control", Ordinal: 0, Status: "active", Title: str("Free Publisher Title")},
			},
			check: func(t *testing.T, got []linkcheck.ArtifactControl, vers []linkcheck.VersionKey) {
				require.Equal(t, []linkcheck.VersionKey{
					{Code: "fw-alpha", Version: "v1"},
					{Code: "fw-alpha", Version: "v2"},
					{Code: "fw-beta", Version: "v1"},
					{Code: "fw-empty", Version: "v1"},
				}, vers)
				require.Len(t, got, 4)
				require.Equal(t, "Approved C-1", got[0].Title)
				require.Nil(t, got[0].Supersedes)
				require.Nil(t, got[0].Amends)

				require.Equal(t, "", got[1].Title)
				require.Equal(t, &knowledge.ControlKey{Code: "fw-alpha", Version: "v1", Citation: "C-1"}, got[1].Supersedes)
				require.Nil(t, got[1].Amends)

				require.Equal(t, "Approved Amendment", got[2].Title)
				require.Nil(t, got[2].Supersedes)
				require.Equal(t, &knowledge.ControlKey{Code: "fw-alpha", Version: "v1", Citation: "C-1"}, got[2].Amends)

				require.Equal(t, "Free Publisher Title", got[3].Title)

				indexed, err := linkcheck.NewControls(got, vers)
				require.NoError(t, err)
				require.True(t, indexed.HasVersion(linkcheck.VersionKey{Code: "fw-empty", Version: "v1"}))
				rec, _, ok := indexed.Lookup(knowledge.ControlKey{Code: "fw-alpha", Version: "v1", Citation: "C-2"})
				require.True(t, ok)
				require.Equal(t, 2, rec.Ordinal)
				require.Equal(t, "", rec.Title)
				require.Equal(t, &knowledge.ControlKey{Code: "fw-alpha", Version: "v1", Citation: "C-1"}, rec.Supersedes)

				amendRec, _, ok := indexed.Lookup(knowledge.ControlKey{Code: "fw-alpha", Version: "v2", Citation: "C-1"})
				require.True(t, ok)
				require.Equal(t, &knowledge.ControlKey{Code: "fw-alpha", Version: "v1", Citation: "C-1"}, amendRec.Amends)
			},
		},
		{
			name: "unresolvable supersedes",
			controls: []Control{
				{Code: "fw-alpha", Version: "v1", Citation: "C-2", Kind: "clause", Ordinal: 0, Status: "active", Supersedes: str("C-99")},
			},
			wantErr: "unknown database identity",
		},
		{
			name: "unresolvable amends target",
			controls: []Control{
				{Code: "fw-alpha", Version: "v2", Citation: "C-1", Kind: "amendment", Ordinal: 0, Status: "active", Amends: str("C-99")},
			},
			wantErr: "unknown database identity",
		},
		{
			name: "amends on version without base amends",
			controls: []Control{
				{Code: "fw-alpha", Version: "v1", Citation: "C-1", Kind: "amendment", Ordinal: 0, Status: "active", Amends: str("C-1")},
			},
			wantErr: "unknown database identity",
		},
		{
			name: "amends on unlisted version does not fall back to own version",
			controls: []Control{
				{Code: "fw-unlisted", Version: "v2", Citation: "C-1", Kind: "amendment", Ordinal: 0, Status: "active", Amends: str("C-1")},
			},
			wantErr: "unknown database identity",
		},
		{
			name: "unresolvable parent",
			controls: []Control{
				{Code: "fw-alpha", Version: "v1", Citation: "C-2", Kind: "clause", Ordinal: 0, Status: "active", Parent: str("C-1")},
			},
			wantErr: "unknown database identity",
		},
		{
			name: "duplicate control identity",
			controls: []Control{
				{Code: "fw-alpha", Version: "v1", Citation: "C-1", Kind: "clause", Ordinal: 0, Status: "active"},
				{Code: "fw-alpha", Version: "v1", Citation: "C-1", Kind: "clause", Ordinal: 1, Status: "active"},
			},
			wantErr: "duplicate control identity",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, vers, err := linkCheckControls(tc.controls, versions)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				if tc.wantErr == "unknown database identity" {
					known := make(map[relate.Key]int64, len(tc.controls))
					for i, c := range tc.controls {
						known[relate.Key{Code: c.Code, Version: c.Version, Citation: c.Citation}] = int64(i + 1)
					}
					_, sharedErr := resolveControlLineage(tc.controls[len(tc.controls)-1], versions, known)
					require.ErrorContains(t, sharedErr, tc.wantErr)
				}
				return
			}
			require.NoError(t, err)
			tc.check(t, got, vers)
		})
	}
}
