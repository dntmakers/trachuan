package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
)

type fakeVerifiedLaw struct {
	release  lawinput.ReleaseEntry
	manifest []byte
	bundle   []byte
	closed   int
	closeErr error
}

func (f *fakeVerifiedLaw) Release() lawinput.ReleaseEntry { return f.release }
func (f *fakeVerifiedLaw) ManifestBytes() []byte          { return bytes.Clone(f.manifest) }
func (f *fakeVerifiedLaw) BundleBytes() []byte            { return bytes.Clone(f.bundle) }
func (f *fakeVerifiedLaw) Close() error {
	f.closed++
	return f.closeErr
}

func syntheticControlLawEntry(id, country, docKey, anchor, citation, quote string) string {
	h := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	return fmt.Sprintf(`- id: %q
  kind: control_law_link
  target: { key: %q, anchor: %q }
  claim: { control: { code: "fw-alpha", version: "v1", citation: %q }, relation_kind: related }
  evidence: { quote: %q }
  depends:
    contract: 1
    target:
      number_norm: "1/2099/ND-CP"
      text_source: "source_tree"
      text_sha256: %q
      heading_sha256: %q
      ancestors: []
    target_own_sha256: %q
    control_sha256: %q
  reviewed: { date: "2099-11-18", by: "owner", method: "human" }
`, id, docKey, anchor, citation, quote, h("a"), h("b"), h("d"), h("e"))
}

func syntheticReviewDecisionEntry(id string) string {
	h := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	return fmt.Sprintf(`- id: %q
  kind: review_decision
  target: { finding: %q }
  claim: { reason_code: expected, reason: "synthetic finding decision" }
  depends:
    fingerprint: %q
    semantics: 1
    first_rel: "20990101"
  reviewed: { date: "2099-11-18", by: "owner", method: "human" }
`, id, h("1"), h("2"))
}

func syntheticLawRelease(country, rel string, manifestBytes, bundleBytes []byte) *fakeVerifiedLaw {
	return &fakeVerifiedLaw{
		release: lawinput.ReleaseEntry{
			Country:        country,
			Rel:            rel,
			Sequence:       7,
			ManifestSHA256: digest(manifestBytes),
			DumpSHA256:     strings.Repeat("c", 64),
			DumpSize:       4096,
			SchemaVersion:  9,
		},
		manifest: manifestBytes,
		bundle:   bundleBytes,
	}
}

func syntheticLawVerifyResult(v *fakeVerifiedLaw) *releaseverify.Result {
	return &releaseverify.Result{
		Manifest: releaseverify.Manifest{
			"country":        v.release.Country,
			"rel":            v.release.Rel,
			"sequence":       json.Number(fmt.Sprintf("%d", v.release.Sequence)),
			"schema_version": json.Number(fmt.Sprintf("%d", v.release.SchemaVersion)),
			"dump": map[string]any{
				"object": v.release.Country + "/" + v.release.Rel + "/corpus.dump",
				"sha256": v.release.DumpSHA256,
				"size":   json.Number(fmt.Sprintf("%d", v.release.DumpSize)),
			},
		},
		ManifestBytes: bytes.Clone(v.manifest),
		BundleBytes:   bytes.Clone(v.bundle),
		SHA256:        v.release.ManifestSHA256,
	}
}

func syntheticProjectionForTargets(targets []lawinput.Target) lawinput.Projection {
	projected := make([]lawinput.ProjectedTarget, len(targets))
	for i, target := range targets {
		projected[i] = lawinput.ProjectedTarget{
			DocumentKey: target.DocumentKey,
			Anchor:      target.Anchor,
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
			Text:      "synthetic provision text",
			Heading:   "Article 1",
			Ancestors: []lawinput.ProjectedAncestor{},
			OwnText:   "synthetic own text",
		}
	}
	return lawinput.Projection{
		Version: lawinput.ProjectionVersion,
		Targets: projected,
	}
}

func TestDefaultLawSeams_AreRealFunctions(t *testing.T) {
	resolvedSig := resolveLawSignatureVerifier(nil)
	require.NotNil(t, resolvedSig)
	require.Equal(t, reflect.ValueOf(releaseverify.Verify).Pointer(), reflect.ValueOf(resolvedSig).Pointer())

	resolvedVerify := resolveLawInputVerifier(nil)
	require.NotNil(t, resolvedVerify)
	require.Equal(t, reflect.ValueOf(defaultLawInputVerify).Pointer(), reflect.ValueOf(resolvedVerify).Pointer())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := resolvedVerify(ctx, lawinput.Selection{Country: "vn", Rel: "20990101", Dir: "/tmp/nonexistent"})
	require.ErrorContains(t, err, "verify law input")

	resolvedRestore := resolveLawInputRestorer(nil)
	require.NotNil(t, resolvedRestore)
	require.Equal(t, reflect.ValueOf(defaultLawInputRestore).Pointer(), reflect.ValueOf(resolvedRestore).Pointer())
	_, err = resolvedRestore(context.Background(), (*lawinput.Verified)(nil), nil, lawinput.RestoreConfig{})
	require.ErrorContains(t, err, "missing verified law release")

	work := fixture(t)
	toolDir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	pgRestore := filepath.Join(toolDir, "pg_restore")
	require.NoError(t, os.WriteFile(pgRestore, []byte("#!/bin/sh\nexit 0\n"), 0700))
	t.Setenv("PGSSLMODE", "")
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", "postgres://corpus_builder:invented@127.0.0.1:25433/postgres")
	t.Setenv("CORPUS_BUILDER_TEMPLATE", "custom_template")
	t.Setenv("CORPUS_PG_RESTORE", pgRestore)
	envCfg, err := ConfigFromEnv()
	require.NoError(t, err)
	cfg, err := lawRestoreConfig(envCfg)
	require.NoError(t, err)
	checkedWork, err := checkedDir(work)
	require.NoError(t, err)
	require.Equal(t, "postgres://corpus_builder:invented@127.0.0.1:25433/postgres?sslmode=prefer", cfg.BuilderURL)
	require.Equal(t, "corpus_builder", cfg.BuilderRole)
	require.Equal(t, "custom_template", cfg.Template)
	require.Equal(t, pgRestore, cfg.PgRestore)
	require.Equal(t, filepath.Join(checkedWork, "tmp"), cfg.TempDir)
}

func TestSnapshotLaw_NoLinkEntriesSkipsVerifyAndRestore(t *testing.T) {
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
			source, _, err := prepare()
			require.NoError(t, err)
			if tc.content != "" {
				require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(tc.content), 0600))
			}
			base := filepath.Join(work, "20990101")
			require.NoError(t, os.MkdirAll(base, 0700))
			base, err = checkedDir(base)
			require.NoError(t, err)
			verifyCalls := 0
			restoreCalls := 0
			opts := RunOptions{
				ParserTable: parse.Default(),
				OCRCapture:  &fakeCapture{},
				law: lawRunOptions{
					verify: func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
						verifyCalls++
						return nil, errors.New("must not verify")
					},
					restore: func(context.Context, verifiedLawInput, []lawinput.Target, lawinput.RestoreConfig) (lawinput.Result, error) {
						restoreCalls++
						return lawinput.Result{}, errors.New("must not restore")
					},
				},
			}
			request := DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}
			require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
			require.Zero(t, verifyCalls)
			require.Zero(t, restoreCalls)
			snap := snapshotManifestMap(t, base)
			require.Equal(t, []any{}, snap["law_releases"])
			inputs := snap["inputs"].(map[string]any)
			outputs := snap["outputs"].(map[string]any)
			for _, key := range lawFrozenInputs("vn") {
				require.NotContains(t, inputs, key)
				require.NotContains(t, outputs, key)
			}
		})
	}
}

type lawSeamCounters struct {
	verify  int
	restore int
	sig     int
}

func refusingLawSeams(c *lawSeamCounters) lawRunOptions {
	return lawRunOptions{
		verify: func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
			c.verify++
			return nil, errors.New("unexpected verify call")
		},
		restore: func(context.Context, verifiedLawInput, []lawinput.Target, lawinput.RestoreConfig) (lawinput.Result, error) {
			c.restore++
			return lawinput.Result{}, errors.New("unexpected restore call")
		},
		verifySignature: func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			c.sig++
			return nil, errors.New("unexpected signature call")
		},
	}
}

func rewriteFrozenProjection(t *testing.T, base string, projBytes []byte) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "law", "vn", "projection.json"), projBytes, 0600))
	m := snapshotManifestMap(t, base)
	m["inputs"].(map[string]any)["law/vn/projection.json"] = digest(projBytes)
	m["outputs"].(map[string]any)["law/vn/projection.json"] = digest(projBytes)
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "manifest.json"), raw, 0600))
}

func TestSnapshotLaw_SelectionRefusals(t *testing.T) {
	t.Run("missing needed selection", func(t *testing.T) {
		work := fixture(t)
		source, _, err := prepare()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(syntheticControlLawEntry("link-1", "vn", "vn:vbpl:1", "dieu-5", "A-2", "synthetic exact quote text")), 0600))
		base := filepath.Join(work, "20990101")
		require.NoError(t, os.MkdirAll(base, 0700))
		base, err = checkedDir(base)
		require.NoError(t, err)
		var counts lawSeamCounters
		opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, law: refusingLawSeams(&counts)}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "missing law release selection for country vn")
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
		require.NoDirExists(t, filepath.Join(base, "snapshot"))
	})

	t.Run("extra selection with no knowledge file", func(t *testing.T) {
		work := fixture(t)
		source, _, err := prepare()
		require.NoError(t, err)
		base := filepath.Join(work, "20990101")
		require.NoError(t, os.MkdirAll(base, 0700))
		base, err = checkedDir(base)
		require.NoError(t, err)
		var counts lawSeamCounters
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
			law:         refusingLawSeams(&counts),
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "extra law release selection for country vn")
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
		require.NoDirExists(t, filepath.Join(base, "snapshot"))
	})

	t.Run("extra selection with non-link knowledge file", func(t *testing.T) {
		work := fixture(t)
		source, _, err := prepare()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(syntheticReviewDecisionEntry("dec-001")), 0600))
		base := filepath.Join(work, "20990101")
		require.NoError(t, os.MkdirAll(base, 0700))
		base, err = checkedDir(base)
		require.NoError(t, err)
		var counts lawSeamCounters
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
			law:         refusingLawSeams(&counts),
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "extra law release selection for country vn")
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
		require.NoDirExists(t, filepath.Join(base, "snapshot"))
	})

	t.Run("duplicate country refused via ParseSelections", func(t *testing.T) {
		work := fixture(t)
		source, _, err := prepare()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(syntheticControlLawEntry("link-1", "vn", "vn:vbpl:1", "dieu-5", "A-2", "synthetic exact quote text")), 0600))
		base := filepath.Join(work, "20990101")
		require.NoError(t, os.MkdirAll(base, 0700))
		base, err = checkedDir(base)
		require.NoError(t, err)
		var counts lawSeamCounters
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{
				{Country: "vn", Rel: "20990101", Dir: "/tmp/law-a"},
				{Country: "vn", Rel: "20990102", Dir: "/tmp/law-b"},
			},
			law: refusingLawSeams(&counts),
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "duplicate law release selection for country")
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
		require.NoDirExists(t, filepath.Join(base, "snapshot"))
	})

	t.Run("unsupported country refused via ParseSelections", func(t *testing.T) {
		work := fixture(t)
		source, _, err := prepare()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile("sources/la-knowledge.yaml", []byte(syntheticControlLawEntry("link-la", "la", "la:vbpl:1", "dieu-1", "A-2", "synthetic exact quote text")), 0600))
		base := filepath.Join(work, "20990101")
		require.NoError(t, os.MkdirAll(base, 0700))
		base, err = checkedDir(base)
		require.NoError(t, err)
		var counts lawSeamCounters
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "la", Rel: "20990101", Dir: "/tmp/law-la"}},
			law:         refusingLawSeams(&counts),
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "unsupported law release country")
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
		require.NoDirExists(t, filepath.Join(base, "snapshot"))
	})

	t.Run("verified release mismatch on rel or country refused and closed", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			gotCountry string
			gotRel     string
		}{
			{"wrong rel", "vn", "20990102"},
			{"wrong country", "la", "20990101"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				work := fixture(t)
				source, _, err := prepare()
				require.NoError(t, err)
				require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(syntheticControlLawEntry("link-1", "vn", "vn:vbpl:1", "dieu-5", "A-2", "synthetic exact quote text")), 0600))
				base := filepath.Join(work, "20990101")
				require.NoError(t, os.MkdirAll(base, 0700))
				base, err = checkedDir(base)
				require.NoError(t, err)
				fake := syntheticLawRelease(tc.gotCountry, tc.gotRel, []byte(`{"synthetic":"manifest"}`), []byte(`{"synthetic":"bundle"}`))
				var counts lawSeamCounters
				lawOpts := refusingLawSeams(&counts)
				lawOpts.verify = func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
					counts.verify++
					return fake, nil
				}
				opts := RunOptions{
					ParserTable: parse.Default(),
					OCRCapture:  &fakeCapture{},
					LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
					law:         lawOpts,
				}
				err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
				require.ErrorContains(t, err, "verified law release identity mismatch for vn")
				require.Equal(t, 1, counts.verify)
				require.Zero(t, counts.restore)
				require.Zero(t, counts.sig)
				require.Equal(t, 1, fake.closed)
				require.NoDirExists(t, filepath.Join(base, "snapshot"))
			})
		}
	})
}

func TestSnapshotLaw_FullPathFreezesSortedTargetsAndClosesVerified(t *testing.T) {
	work := fixture(t)
	knowledgeContent := syntheticControlLawEntry("link-1", "vn", "vn:vbpl:2", "dieu-2", "A-2", "synthetic exact quote three") +
		syntheticControlLawEntry("link-2", "vn", "vn:vbpl:1", "dieu-5", "A-2", "synthetic exact quote one") +
		syntheticControlLawEntry("link-3", "vn", "vn:vbpl:1", "dieu-5", "A-2(1)", "synthetic exact quote two") +
		syntheticControlLawEntry("link-4", "vn", "vn:vbpl:1", "dieu-2", "A-2", "synthetic exact quote four")
	knowledgeBytes := []byte(knowledgeContent)
	require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", knowledgeBytes, 0600))

	manifestBytes := []byte(`{"country":"vn","rel":"20990101","synthetic":"manifest"}`)
	bundleBytes := []byte(`{"synthetic":"bundle"}`)
	fake := syntheticLawRelease("vn", "20990101", manifestBytes, bundleBytes)
	var gotTargets []lawinput.Target
	var expectedProj lawinput.Projection

	opts := RunOptions{
		ParserTable:       parse.Default(),
		OCRCapture:        &fakeCapture{},
		LawReleases:       []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
		projectDownstream: syntheticDownstreamProjector,
		inspectRestored:   syntheticRestoredInspector,
		law: lawRunOptions{
			verify: func(_ context.Context, sel lawinput.Selection) (verifiedLawInput, error) {
				require.Equal(t, lawinput.Selection{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}, sel)
				return fake, nil
			},
			restore: func(_ context.Context, verified verifiedLawInput, targets []lawinput.Target, _ lawinput.RestoreConfig) (lawinput.Result, error) {
				require.Same(t, fake, verified)
				gotTargets = append([]lawinput.Target(nil), targets...)
				expectedProj = syntheticProjectionForTargets(targets)
				return lawinput.Result{
					Release:       fake.release,
					ManifestBytes: bytes.Clone(manifestBytes),
					BundleBytes:   bytes.Clone(bundleBytes),
					Projection:    expectedProj,
				}, nil
			},
			verifySignature: func(_ context.Context, kind releaseverify.Kind, country, rel string, m, b []byte) (*releaseverify.Result, error) {
				require.Equal(t, releaseverify.Law, kind)
				require.Equal(t, "vn", country)
				require.Equal(t, "20990101", rel)
				require.Equal(t, manifestBytes, m)
				require.Equal(t, bundleBytes, b)
				return syntheticLawVerifyResult(fake), nil
			},
		},
	}

	var out bytes.Buffer
	require.NoError(t, testRunWithOptions(context.Background(), "20990101", &out, fakeEmbedder{}, fakeDatabase{}, opts))
	require.Equal(t, 1, fake.closed)
	require.Equal(t, []lawinput.Target{
		{DocumentKey: "vn:vbpl:1", Anchor: "dieu-2"},
		{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"},
		{DocumentKey: "vn:vbpl:2", Anchor: "dieu-2"},
	}, gotTargets)

	base := filepath.Join(work, "20990101")
	snap := snapshotManifestMap(t, base)
	expectedProjBytes, err := lawinput.MarshalProjection(expectedProj)
	require.NoError(t, err)

	expectedFiles := map[string][]byte{
		"sources/vn-knowledge.yaml":     knowledgeBytes,
		"law/vn/manifest.json":          manifestBytes,
		"law/vn/manifest.sigstore.json": bundleBytes,
		"law/vn/projection.json":        expectedProjBytes,
	}
	inputs := snap["inputs"].(map[string]any)
	outputs := snap["outputs"].(map[string]any)
	for name, wantBytes := range expectedFiles {
		gotBytes, readErr := os.ReadFile(filepath.Join(base, "snapshot", filepath.FromSlash(name)))
		require.NoError(t, readErr, name)
		require.Equal(t, wantBytes, gotBytes, name)
		require.Equal(t, digest(wantBytes), inputs[name], name)
		require.Equal(t, digest(wantBytes), outputs[name], name)
	}
	lawReleases := snap["law_releases"].([]any)
	require.Len(t, lawReleases, 1)
	entry := lawReleases[0].(map[string]any)
	require.Equal(t, "vn", entry["country"])
	require.Equal(t, "20990101", entry["rel"])
	require.EqualValues(t, 7, entry["sequence"])
	require.Equal(t, digest(manifestBytes), entry["manifest_sha256"])
	require.Equal(t, strings.Repeat("c", 64), entry["dump_sha256"])
	require.EqualValues(t, 4096, entry["dump_size"])
	require.EqualValues(t, 9, entry["schema_version"])
}

func TestSnapshotLaw_RestoreFailureLeavesNoSnapshotAndClosesVerified(t *testing.T) {
	work := fixture(t)
	source, _, err := prepare()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(syntheticControlLawEntry("link-1", "vn", "vn:vbpl:1", "dieu-5", "A-2", "sensitive law quote phrase")), 0600))
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	fake := syntheticLawRelease("vn", "20990101", []byte(`{"synthetic":"manifest"}`), []byte(`{"synthetic":"bundle"}`))
	var counts lawSeamCounters
	lawOpts := refusingLawSeams(&counts)
	lawOpts.verify = func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
		counts.verify++
		return fake, nil
	}
	lawOpts.restore = func(context.Context, verifiedLawInput, []lawinput.Target, lawinput.RestoreConfig) (lawinput.Result, error) {
		counts.restore++
		return lawinput.Result{}, errors.New("synthetic provision heading secret law text")
	}
	opts := RunOptions{
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
		law:         lawOpts,
	}
	err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
	require.ErrorContains(t, err, "restore law release vn")
	require.NotContains(t, err.Error(), "secret law text")
	require.NotContains(t, err.Error(), "sensitive law quote phrase")
	require.Equal(t, 1, counts.verify)
	require.Equal(t, 1, counts.restore)
	require.Zero(t, counts.sig)
	require.Equal(t, 1, fake.closed)
	require.NoDirExists(t, filepath.Join(base, "snapshot"))
}

func TestSnapshotLaw_ManifestDecodeRefusals(t *testing.T) {
	work := fixture(t)
	source, _, err := prepare()
	require.NoError(t, err)
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	request := DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}
	require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}))
	rawBase, err := os.ReadFile(filepath.Join(base, "snapshot", "manifest.json"))
	require.NoError(t, err)

	addLaw := func(m map[string]any, cc string) {
		manifestHash := strings.Repeat("a", 64)
		m["law_releases"] = []any{map[string]any{
			"country":         cc,
			"rel":             "20990101",
			"sequence":        1,
			"manifest_sha256": manifestHash,
			"dump_sha256":     strings.Repeat("b", 64),
			"dump_size":       1024,
			"schema_version":  9,
		}}
		hashes := map[string]string{
			lawKnowledgeInput(cc):  strings.Repeat("1", 64),
			lawManifestInput(cc):   manifestHash,
			lawSigstoreInput(cc):   strings.Repeat("3", 64),
			lawProjectionInput(cc): strings.Repeat("4", 64),
		}
		for k, h := range hashes {
			m["inputs"].(map[string]any)[k] = h
			m["outputs"].(map[string]any)[k] = h
		}
	}

	cases := []struct {
		name    string
		mutate  func(map[string]any)
		wantErr string
	}{
		{"valid with all four keys", func(m map[string]any) { addLaw(m, "vn") }, ""},
		{"entry without keys", func(m map[string]any) {
			m["law_releases"] = []any{map[string]any{
				"country":         "vn",
				"rel":             "20990101",
				"sequence":        1,
				"manifest_sha256": strings.Repeat("a", 64),
				"dump_sha256":     strings.Repeat("b", 64),
				"dump_size":       1024,
				"schema_version":  9,
			}}
		}, "snapshot law input sources/vn-knowledge.yaml missing"},
		{"missing knowledge key", func(m map[string]any) {
			addLaw(m, "vn")
			delete(m["inputs"].(map[string]any), lawKnowledgeInput("vn"))
			delete(m["outputs"].(map[string]any), lawKnowledgeInput("vn"))
		}, "snapshot law input sources/vn-knowledge.yaml missing"},
		{"missing manifest key", func(m map[string]any) {
			addLaw(m, "vn")
			delete(m["inputs"].(map[string]any), lawManifestInput("vn"))
			delete(m["outputs"].(map[string]any), lawManifestInput("vn"))
		}, "snapshot law input law/vn/manifest.json missing"},
		{"missing sigstore key", func(m map[string]any) {
			addLaw(m, "vn")
			delete(m["inputs"].(map[string]any), lawSigstoreInput("vn"))
			delete(m["outputs"].(map[string]any), lawSigstoreInput("vn"))
		}, "snapshot law input law/vn/manifest.sigstore.json missing"},
		{"missing projection key", func(m map[string]any) {
			addLaw(m, "vn")
			delete(m["inputs"].(map[string]any), lawProjectionInput("vn"))
			delete(m["outputs"].(map[string]any), lawProjectionInput("vn"))
		}, "snapshot law input law/vn/projection.json missing"},
		{"null law key", func(m map[string]any) {
			addLaw(m, "vn")
			m["inputs"].(map[string]any)[lawProjectionInput("vn")] = nil
			delete(m["outputs"].(map[string]any), lawProjectionInput("vn"))
		}, "snapshot law input law/vn/projection.json missing"},
		{"unlisted country knowledge key", func(m map[string]any) {
			h := strings.Repeat("9", 64)
			m["inputs"].(map[string]any)[lawKnowledgeInput("vn")] = h
			m["outputs"].(map[string]any)[lawKnowledgeInput("vn")] = h
		}, "snapshot unexpected law input sources/vn-knowledge.yaml"},
		{"unlisted country null knowledge key", func(m map[string]any) {
			m["inputs"].(map[string]any)[lawKnowledgeInput("vn")] = nil
		}, "snapshot unexpected law input sources/vn-knowledge.yaml"},
		{"unlisted country law manifest key", func(m map[string]any) {
			h := strings.Repeat("9", 64)
			m["inputs"].(map[string]any)[lawManifestInput("vn")] = h
			m["outputs"].(map[string]any)[lawManifestInput("vn")] = h
		}, "snapshot unexpected law input law/vn/manifest.json"},
		{"unlisted law key in outputs only", func(m map[string]any) {
			h := strings.Repeat("9", 64)
			m["outputs"].(map[string]any)[lawManifestInput("vn")] = h
		}, "snapshot unexpected law output law/vn/manifest.json"},
		{"unlisted knowledge key in outputs only", func(m map[string]any) {
			h := strings.Repeat("9", 64)
			m["outputs"].(map[string]any)[lawKnowledgeInput("vn")] = h
		}, "snapshot unexpected law output sources/vn-knowledge.yaml"},
		{"unlisted law key in inputs only", func(m map[string]any) {
			h := strings.Repeat("9", 64)
			m["inputs"].(map[string]any)[lawManifestInput("vn")] = h
		}, "snapshot unexpected law input law/vn/manifest.json"},
		{"unlisted knowledge key in inputs only", func(m map[string]any) {
			h := strings.Repeat("9", 64)
			m["inputs"].(map[string]any)[lawKnowledgeInput("vn")] = h
		}, "snapshot unexpected law input sources/vn-knowledge.yaml"},
		{"extra law subkey for listed country", func(m map[string]any) {
			addLaw(m, "vn")
			h := strings.Repeat("8", 64)
			m["inputs"].(map[string]any)["law/vn/extra.json"] = h
			m["outputs"].(map[string]any)["law/vn/extra.json"] = h
		}, "snapshot unexpected law input law/vn/extra.json"},
		{"manifest sha mismatch with entry", func(m map[string]any) {
			addLaw(m, "vn")
			h := strings.Repeat("f", 64)
			m["inputs"].(map[string]any)[lawManifestInput("vn")] = h
			m["outputs"].(map[string]any)[lawManifestInput("vn")] = h
		}, "snapshot law manifest digest mismatch"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var doc map[string]any
			require.NoError(t, json.Unmarshal(rawBase, &doc))
			tc.mutate(doc)
			encoded, err := json.Marshal(doc)
			require.NoError(t, err)
			_, err = decodeSnapshotManifest(encoded)
			if tc.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantErr)
			}
		})
	}
}

func TestSnapshotLaw_RetryPaths(t *testing.T) {
	setupSnapshot := func(t *testing.T) (string, string, *fakeVerifiedLaw, []byte, []byte) {
		t.Helper()
		work := fixture(t)
		source, _, err := prepare()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile("sources/vn-knowledge.yaml", []byte(syntheticControlLawEntry("link-1", "vn", "vn:vbpl:1", "dieu-5", "A-2", "synthetic exact quote one")), 0600))
		manifestBytes := []byte(`{"country":"vn","rel":"20990101","synthetic":"manifest-v1"}`)
		bundleBytes := []byte(`{"synthetic":"bundle-v1"}`)
		fake := syntheticLawRelease("vn", "20990101", manifestBytes, bundleBytes)
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
			law: lawRunOptions{
				verify: func(context.Context, lawinput.Selection) (verifiedLawInput, error) { return fake, nil },
				restore: func(_ context.Context, _ verifiedLawInput, targets []lawinput.Target, _ lawinput.RestoreConfig) (lawinput.Result, error) {
					return lawinput.Result{
						Release:       fake.release,
						ManifestBytes: bytes.Clone(manifestBytes),
						BundleBytes:   bytes.Clone(bundleBytes),
						Projection:    syntheticProjectionForTargets(targets),
					}, nil
				},
			},
		}
		base := filepath.Join(work, "20990101")
		require.NoError(t, os.MkdirAll(base, 0700))
		base, err = checkedDir(base)
		require.NoError(t, err)
		require.NoError(t, testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts))
		return work, base, fake, manifestBytes, bundleBytes
	}

	t.Run("retry without flag accepted and makes no restore or dir verify call", func(t *testing.T) {
		work, base, fake, manifestBytes, bundleBytes := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		sigCalls := 0
		verifyCalls := 0
		restoreCalls := 0
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			law: lawRunOptions{
				verify: func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
					verifyCalls++
					return nil, errors.New("must not verify dir")
				},
				restore: func(context.Context, verifiedLawInput, []lawinput.Target, lawinput.RestoreConfig) (lawinput.Result, error) {
					restoreCalls++
					return lawinput.Result{}, errors.New("must not restore")
				},
				verifySignature: func(_ context.Context, kind releaseverify.Kind, country, rel string, m, b []byte) (*releaseverify.Result, error) {
					sigCalls++
					require.Equal(t, releaseverify.Law, kind)
					require.Equal(t, "vn", country)
					require.Equal(t, "20990101", rel)
					require.Equal(t, manifestBytes, m)
					require.Equal(t, bundleBytes, b)
					return syntheticLawVerifyResult(fake), nil
				},
			},
		}
		var out bytes.Buffer
		require.NoError(t, testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &out, nil, nil, opts))
		require.Contains(t, out.String(), "snapshot skipped")
		require.Equal(t, 1, sigCalls)
		require.Zero(t, verifyCalls)
		require.Zero(t, restoreCalls)
	})

	t.Run("retry with same selection accepted and closes verified without restore", func(t *testing.T) {
		work, base, fake, manifestBytes, bundleBytes := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		retryFake := syntheticLawRelease("vn", "20990101", manifestBytes, bundleBytes)
		sigCalls := 0
		verifyCalls := 0
		restoreCalls := 0
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
			law: lawRunOptions{
				verify: func(_ context.Context, sel lawinput.Selection) (verifiedLawInput, error) {
					verifyCalls++
					require.Equal(t, "/tmp/law-vn", sel.Dir)
					return retryFake, nil
				},
				restore: func(context.Context, verifiedLawInput, []lawinput.Target, lawinput.RestoreConfig) (lawinput.Result, error) {
					restoreCalls++
					return lawinput.Result{}, errors.New("must not restore")
				},
				verifySignature: func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
					sigCalls++
					return syntheticLawVerifyResult(fake), nil
				},
			},
		}
		var out bytes.Buffer
		require.NoError(t, testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &out, nil, nil, opts))
		require.Contains(t, out.String(), "snapshot skipped")
		require.Equal(t, 1, sigCalls)
		require.Equal(t, 1, verifyCalls)
		require.Equal(t, 1, retryFake.closed)
		require.Zero(t, restoreCalls)
	})

	t.Run("retry with different rel refused", func(t *testing.T) {
		work, base, _, _, _ := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		var counts lawSeamCounters
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990102", Dir: "/tmp/law-vn-2"}},
			law:         refusingLawSeams(&counts),
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "law release selection for vn does not match frozen snapshot")
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
	})

	t.Run("retry with re-signed directory manifest refused", func(t *testing.T) {
		work, base, fake, _, bundleBytes := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		resigned := syntheticLawRelease("vn", "20990101", []byte(`{"country":"vn","rel":"20990101","synthetic":"manifest-resigned"}`), bundleBytes)
		var counts lawSeamCounters
		lawOpts := refusingLawSeams(&counts)
		lawOpts.verify = func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
			counts.verify++
			return resigned, nil
		}
		lawOpts.verifySignature = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			counts.sig++
			return syntheticLawVerifyResult(fake), nil
		}
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn-resigned"}},
			law:         lawOpts,
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "selected law release for vn does not match frozen release")
		require.Equal(t, 1, counts.sig)
		require.Equal(t, 1, counts.verify)
		require.Zero(t, counts.restore)
		require.Equal(t, 1, resigned.closed)
	})

	t.Run("retry with matching release entry but different manifest bytes refused", func(t *testing.T) {
		work, base, fake, _, bundleBytes := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		differentManifest := &fakeVerifiedLaw{
			release:  fake.release,
			manifest: []byte(`{"country":"vn","rel":"20990101","synthetic":"manifest-altered"}`),
			bundle:   bundleBytes,
		}
		var counts lawSeamCounters
		lawOpts := refusingLawSeams(&counts)
		lawOpts.verify = func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
			counts.verify++
			return differentManifest, nil
		}
		lawOpts.verifySignature = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			counts.sig++
			return syntheticLawVerifyResult(fake), nil
		}
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn-diff-manifest"}},
			law:         lawOpts,
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "selected law release bytes for vn do not match frozen inputs")
		require.Equal(t, 1, counts.sig)
		require.Equal(t, 1, counts.verify)
		require.Zero(t, counts.restore)
		require.Equal(t, 1, differentManifest.closed)
	})

	t.Run("retry with matching release entry but different bundle bytes refused", func(t *testing.T) {
		work, base, fake, manifestBytes, _ := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		differentBundle := &fakeVerifiedLaw{
			release:  fake.release,
			manifest: manifestBytes,
			bundle:   []byte(`{"synthetic":"bundle-v2"}`),
		}
		var counts lawSeamCounters
		lawOpts := refusingLawSeams(&counts)
		lawOpts.verify = func(context.Context, lawinput.Selection) (verifiedLawInput, error) {
			counts.verify++
			return differentBundle, nil
		}
		lawOpts.verifySignature = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			counts.sig++
			return syntheticLawVerifyResult(fake), nil
		}
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn-bundle"}},
			law:         lawOpts,
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "selected law release bytes for vn do not match frozen inputs")
		require.Equal(t, 1, counts.sig)
		require.Equal(t, 1, counts.verify)
		require.Zero(t, counts.restore)
		require.Equal(t, 1, differentBundle.closed)
	})

	t.Run("retry with added country on empty frozen snapshot refused", func(t *testing.T) {
		work := fixture(t)
		source, _, err := prepare()
		require.NoError(t, err)
		base := filepath.Join(work, "20990101")
		require.NoError(t, os.MkdirAll(base, 0700))
		base, err = checkedDir(base)
		require.NoError(t, err)
		require.NoError(t, testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "first", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}}))
		var counts lawSeamCounters
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			LawReleases: []lawinput.Selection{{Country: "vn", Rel: "20990101", Dir: "/tmp/law-vn"}},
			law:         refusingLawSeams(&counts),
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "law release selections count does not match frozen snapshot")
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
	})

	t.Run("changed frozen projection refused by hash check", func(t *testing.T) {
		work, base, _, _, _ := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		alteredProj := syntheticProjectionForTargets([]lawinput.Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}})
		alteredProj.Targets[0].Heading = "Article 1 changed"
		alteredBytes, err := lawinput.MarshalProjection(alteredProj)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "law", "vn", "projection.json"), alteredBytes, 0600))
		var counts lawSeamCounters
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			law:         refusingLawSeams(&counts),
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "snapshot input changed")
		require.Zero(t, counts.sig)
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
	})

	t.Run("frozen verifier refusal fails retry", func(t *testing.T) {
		work, base, _, _, _ := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		var counts lawSeamCounters
		lawOpts := refusingLawSeams(&counts)
		lawOpts.verifySignature = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			counts.sig++
			return nil, errors.New("signature check failed")
		}
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			law:         lawOpts,
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "verify frozen law release vn")
		require.Equal(t, 1, counts.sig)
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
	})

	t.Run("retry non-canonical frozen projection refused by ParseProjection", func(t *testing.T) {
		work, base, fake, _, _ := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		nonCanonical := []byte("{\n  \"version\": 1,\n  \"targets\": []\n}\n")
		rewriteFrozenProjection(t, base, nonCanonical)
		var counts lawSeamCounters
		lawOpts := refusingLawSeams(&counts)
		lawOpts.verifySignature = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			counts.sig++
			return syntheticLawVerifyResult(fake), nil
		}
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			law:         lawOpts,
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "parse frozen law projection vn")
		require.Equal(t, 1, counts.sig)
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
	})

	t.Run("retry canonical frozen projection with wrong targets refused", func(t *testing.T) {
		work, base, fake, _, _ := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		wrongTargetsBytes, err := lawinput.MarshalProjection(lawinput.Projection{
			Version: lawinput.ProjectionVersion,
			Targets: []lawinput.ProjectedTarget{},
		})
		require.NoError(t, err)
		rewriteFrozenProjection(t, base, wrongTargetsBytes)
		var counts lawSeamCounters
		lawOpts := refusingLawSeams(&counts)
		lawOpts.verifySignature = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			counts.sig++
			return syntheticLawVerifyResult(fake), nil
		}
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			law:         lawOpts,
		}
		err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "law projection targets do not match knowledge entries")
		require.Equal(t, 1, counts.sig)
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
	})

	t.Run("retry canonical frozen projection with matching targets accepted control", func(t *testing.T) {
		work, base, fake, _, _ := setupSnapshot(t)
		source, _, err := prepare()
		require.NoError(t, err)
		rewrittenProj := syntheticProjectionForTargets([]lawinput.Target{{DocumentKey: "vn:vbpl:1", Anchor: "dieu-5"}})
		rewrittenProj.Targets[0].Heading = "Article 1 rewritten"
		rewrittenBytes, err := lawinput.MarshalProjection(rewrittenProj)
		require.NoError(t, err)
		rewriteFrozenProjection(t, base, rewrittenBytes)
		var counts lawSeamCounters
		lawOpts := refusingLawSeams(&counts)
		lawOpts.verifySignature = func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			counts.sig++
			return syntheticLawVerifyResult(fake), nil
		}
		opts := RunOptions{
			ParserTable: parse.Default(),
			OCRCapture:  &fakeCapture{},
			law:         lawOpts,
		}
		var out bytes.Buffer
		require.NoError(t, testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "retry", WorkDir: work, Rel: "20990101"}, source, &out, nil, nil, opts))
		require.Contains(t, out.String(), "snapshot skipped")
		require.Equal(t, 1, counts.sig)
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
	})
}

func TestSnapshotLaw_MalformedKnowledgeFileNameRefused(t *testing.T) {
	for _, name := range []string{"VN-knowledge.yaml", "vnm-knowledge.yaml", "-knowledge.yaml"} {
		t.Run(name, func(t *testing.T) {
			work := fixture(t)
			source, _, err := prepare()
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join("sources", name), []byte("[]\n"), 0600))
			base := filepath.Join(work, "20990101")
			require.NoError(t, os.MkdirAll(base, 0700))
			base, err = checkedDir(base)
			require.NoError(t, err)
			var counts lawSeamCounters
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, law: refusingLawSeams(&counts)}
			err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
			require.ErrorContains(t, err, "invalid knowledge file country code")
			require.Zero(t, counts.verify)
			require.Zero(t, counts.restore)
			require.Zero(t, counts.sig)
			require.NoDirExists(t, filepath.Join(base, "snapshot"))
		})
	}

	t.Run("other yaml extensions ignored", func(t *testing.T) {
		work := fixture(t)
		source, _, err := prepare()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join("sources", "VN-notes.yaml"), []byte("ignored\n"), 0600))
		base := filepath.Join(work, "20990101")
		require.NoError(t, os.MkdirAll(base, 0700))
		base, err = checkedDir(base)
		require.NoError(t, err)
		var counts lawSeamCounters
		opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, law: refusingLawSeams(&counts)}
		require.NoError(t, testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts))
		require.Zero(t, counts.verify)
		require.Zero(t, counts.restore)
		require.Zero(t, counts.sig)
	})
}

func TestSnapshotLaw_SymlinkKnowledgeFileRefused(t *testing.T) {
	work := fixture(t)
	source, _, err := prepare()
	require.NoError(t, err)
	realPath := filepath.Join(filepath.Dir(source), "real-knowledge.yaml")
	require.NoError(t, os.WriteFile(realPath, []byte("[]\n"), 0600))
	require.NoError(t, os.Symlink(realPath, "sources/vn-knowledge.yaml"))
	base := filepath.Join(work, "20990101")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	var counts lawSeamCounters
	opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, law: refusingLawSeams(&counts)}
	err = testRunStep(context.Background(), base, "snapshot", DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990101"}, source, &bytes.Buffer{}, nil, nil, opts)
	require.ErrorContains(t, err, "knowledge file for vn must not be a symlink")
	require.Zero(t, counts.verify)
	require.Zero(t, counts.restore)
	require.Zero(t, counts.sig)
	require.NoDirExists(t, filepath.Join(base, "snapshot"))
}

func TestLawRestoreConfig_CarriesToolErrorWithoutReplacingInjectedRestorer(t *testing.T) {
	work := fixture(t)
	cause := errors.New("resolve executable pg_restore: not found")
	restoreCfg, err := lawRestoreConfig(Config{WorkDir: work, PgRestoreErr: cause})
	require.NoError(t, err)
	require.ErrorIs(t, restoreCfg.ConfigErr, cause)
	called := false
	injected := func(context.Context, verifiedLawInput, []lawinput.Target, lawinput.RestoreConfig) (lawinput.Result, error) {
		called = true
		return lawinput.Result{}, nil
	}
	_, err = resolveLawInputRestorer(injected)(t.Context(), nil, nil, restoreCfg)
	require.NoError(t, err)
	require.True(t, called)
}
