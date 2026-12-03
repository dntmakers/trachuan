package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

type syntheticFixture struct {
	base             string
	workDir          string
	signedReleaseDir string
	outDir           string
	rel              string
	previous         *string
	identityBytes    []byte
	changesBytes     []byte
	manifest         releaseverify.Manifest
	manifestBytes    []byte
	bundleBytes      []byte
}

func shaHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func strPtr(s string) *string { return &s }

func makeSampleIdentity(t *testing.T, rel string) []byte {
	t.Helper()
	var buf bytes.Buffer
	err := downstream.WriteIdentity(&buf, downstream.Identity{
		Header: downstream.IdentityHeader{
			Version:  downstream.FormatVersion,
			Rel:      rel,
			LawBasis: map[string]string{"vn": "20990101"},
		},
		Versions: []downstream.VersionRecord{
			{
				ID:          downstream.VersionKey{Code: "fw-alpha", Version: "1.0"},
				Name:        "Invented Alpha",
				Publisher:   "Invented Org",
				Language:    "en",
				Released:    strPtr("2099-01-01"),
				Ordinal:     1,
				Access:      downstream.AccessFree,
				LicenceKind: "cc-by-4.0",
			},
		},
		Controls: []downstream.ControlRecord{
			{
				ID:          downstream.ControlKey{Code: "fw-alpha", Version: "1.0", Citation: "A-1"},
				ControlKind: "control",
				Ordinal:     1,
				Status:      "active",
				Title:       downstream.ControlTitle{Value: "Invented Title", Terms: downstream.TitleTermsPending},
				Text: &downstream.ControlText{
					TitleOriginal: "Original A",
					Body:          "Synthetic free body",
					Notes:         []string{},
					Tables:        []string{},
				},
			},
		},
	})
	require.NoError(t, err)
	return buf.Bytes()
}

func makeBaselineChanges(t *testing.T, rel string) []byte {
	t.Helper()
	var buf bytes.Buffer
	err := downstream.WriteChanges(&buf, downstream.Changes{
		Header: downstream.ChangesHeader{
			Version:  downstream.FormatVersion,
			Rel:      rel,
			Previous: nil,
			Baseline: true,
		},
	})
	require.NoError(t, err)
	return buf.Bytes()
}

func makeFollowupChanges(t *testing.T, rel, prevRel, prevIdentitySHA string, withRecord bool) []byte {
	t.Helper()
	ch := downstream.Changes{
		Header: downstream.ChangesHeader{
			Version: downstream.FormatVersion,
			Rel:     rel,
			Previous: &downstream.PreviousRelease{
				Rel:            prevRel,
				IdentitySHA256: prevIdentitySHA,
			},
			Baseline: false,
		},
	}
	if withRecord {
		ch.Records = []downstream.ChangeRecord{
			{
				Kind:      downstream.ChangeControlAdded,
				ControlID: &downstream.ControlKey{Code: "fw-alpha", Version: "1.0", Citation: "A-2"},
			},
		}
	}
	var buf bytes.Buffer
	require.NoError(t, downstream.WriteChanges(&buf, ch))
	return buf.Bytes()
}

func makeVerifiedManifest(rel string, previous *string, idSHA, chSHA string) releaseverify.Manifest {
	var prev any
	if previous != nil {
		prev = *previous
	}
	return releaseverify.Manifest{
		"kind":        "trachuan.corpus-release",
		"version":     json.Number("1"),
		"corpus_kind": "frameworks",
		"rel":         rel,
		"previous":    prev,
		"report": map[string]any{
			"sha256":       strings.Repeat("d", 64),
			"quality_pass": true,
		},
		"downstream": map[string]any{
			"version":         json.Number("1"),
			"identity_sha256": idSHA,
			"changes_sha256":  chSHA,
		},
	}
}

func signManifestPair(t *testing.T, dir string, m releaseverify.Manifest) ([]byte, []byte) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0700))
	manifestBytes, err := json.Marshal(m)
	require.NoError(t, err)
	bundleBytes := []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","manifest_sha256":"` + shaHex(manifestBytes) + `"}`)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), manifestBytes, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.sigstore.json"), bundleBytes, 0600))
	return manifestBytes, bundleBytes
}

func setupFixture(t *testing.T, rel string, previous *string, identityBytes, changesBytes []byte) syntheticFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home := filepath.Join(base, "home")
	require.NoError(t, os.MkdirAll(home, 0700))
	t.Setenv("HOME", home)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", "")

	workDir := filepath.Join(base, "work")
	evalDir := filepath.Join(workDir, rel, "evaluate")
	require.NoError(t, os.MkdirAll(evalDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(evalDir, IdentityFilename), identityBytes, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(evalDir, ChangesFilename), changesBytes, 0600))

	signedDir := filepath.Join(workDir, "release-inputs", "frameworks-"+rel)
	m := makeVerifiedManifest(rel, previous, shaHex(identityBytes), shaHex(changesBytes))
	manifestBytes, bundleBytes := signManifestPair(t, signedDir, m)

	return syntheticFixture{
		base:             base,
		workDir:          workDir,
		signedReleaseDir: signedDir,
		outDir:           filepath.Join(base, "export-"+rel),
		rel:              rel,
		previous:         previous,
		identityBytes:    identityBytes,
		changesBytes:     changesBytes,
		manifest:         m,
		manifestBytes:    manifestBytes,
		bundleBytes:      bundleBytes,
	}
}

func fakeVerifier(signedManifest, signedBundle, manifestOut, bundleOut []byte, onVerify func()) verifierFunc {
	return func(_ context.Context, kind releaseverify.Kind, country, rel string, gotManifest, gotBundle []byte) (*releaseverify.Result, error) {
		if onVerify != nil {
			onVerify()
		}
		if kind != releaseverify.Frameworks || country != "" {
			return nil, errors.New("unexpected release kind")
		}
		if !bytes.Equal(gotManifest, signedManifest) {
			return nil, errors.New("manifest bytes do not match signed manifest")
		}
		if !bytes.Equal(gotBundle, signedBundle) {
			return nil, errors.New("bundle bytes do not match signed bundle")
		}
		var bundle struct {
			ManifestSHA256 string `json:"manifest_sha256"`
		}
		if err := json.Unmarshal(gotBundle, &bundle); err != nil || bundle.ManifestSHA256 != shaHex(gotManifest) {
			return nil, errors.New("bundle digest does not bind manifest")
		}
		var parsed map[string]any
		dec := json.NewDecoder(bytes.NewReader(gotManifest))
		dec.UseNumber()
		if err := dec.Decode(&parsed); err != nil || parsed == nil {
			return nil, errors.New("invalid manifest JSON")
		}
		if parsed["rel"] != rel {
			return nil, errors.New("valid signature for a different release")
		}
		mb := manifestOut
		if mb == nil {
			mb = bytes.Clone(gotManifest)
		}
		bb := bundleOut
		if bb == nil {
			bb = bytes.Clone(gotBundle)
		}
		return &releaseverify.Result{
			Manifest:      parsed,
			ManifestBytes: mb,
			BundleBytes:   bb,
			SHA256:        shaHex(mb),
		}, nil
	}
}

func requireOCRFS(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("ACL validation requires Darwin")
	}
}

func assertNoStagingDirs(t *testing.T, parentDir string) {
	t.Helper()
	entries, err := os.ReadDir(parentDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		require.False(t, strings.HasPrefix(e.Name(), ".frameworks-export-"), "leftover staging dir %s", e.Name())
	}
}

func TestDefaultVerifier_IsReleaseVerify(t *testing.T) {
	v := resolveVerifier(nil)
	require.NotNil(t, v)
	require.Equal(t, reflect.ValueOf(releaseverify.Verify).Pointer(), reflect.ValueOf(v).Pointer())
}

func TestExport_BaselineAndFollowupRoundTripWithoutDump(t *testing.T) {
	requireOCRFS(t)
	t.Run("baseline without dump or source dir matches golden manifest", func(t *testing.T) {
		rel := "20990101"
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		require.NoDirExists(t, filepath.Join(fx.workDir, rel, "build"))
		require.NoDirExists(t, filepath.Join(fx.workDir, rel, "snapshot"))

		v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
		err := exportWith(context.Background(), Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           fx.outDir,
		}, v, nil)
		require.NoError(t, err)

		entries, err := os.ReadDir(fx.outDir)
		require.NoError(t, err)
		require.Len(t, entries, 5)
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		require.ElementsMatch(t, bundleFilenames[:], names)

		gotID, err := os.ReadFile(filepath.Join(fx.outDir, IdentityFilename))
		require.NoError(t, err)
		require.Equal(t, fx.identityBytes, gotID)
		gotCh, err := os.ReadFile(filepath.Join(fx.outDir, ChangesFilename))
		require.NoError(t, err)
		require.Equal(t, fx.changesBytes, gotCh)
		gotRelM, err := os.ReadFile(filepath.Join(fx.outDir, ReleaseManifestFilename))
		require.NoError(t, err)
		require.Equal(t, fx.manifestBytes, gotRelM)
		gotBundle, err := os.ReadFile(filepath.Join(fx.outDir, ReleaseSigstoreFilename))
		require.NoError(t, err)
		require.Equal(t, fx.bundleBytes, gotBundle)

		gotExportManifest, err := os.ReadFile(filepath.Join(fx.outDir, ExportManifestFilename))
		require.NoError(t, err)
		wantGolden := fmt.Sprintf(
			`{"corpus_kind":"frameworks","files":{"changes.jsonl":{"sha256":"%s","size":%d},"identity.jsonl":{"sha256":"%s","size":%d}},"kind":"trachuan.frameworks-export","previous":null,"rel":"%s","version":1}`,
			shaHex(fx.changesBytes), len(fx.changesBytes), shaHex(fx.identityBytes), len(fx.identityBytes), rel,
		)
		require.Equal(t, wantGolden, string(gotExportManifest))
		assertNoStagingDirs(t, filepath.Dir(fx.outDir))
	})

	t.Run("followup with predecessor and empty comparison matches golden manifest", func(t *testing.T) {
		rel := "20990102"
		prevRel := "20990101"
		prevSHA := strings.Repeat("e", 64)
		for _, withRecord := range []bool{false, true} {
			name := "empty-comparison"
			if withRecord {
				name = "with-changes"
			}
			t.Run(name, func(t *testing.T) {
				fx := setupFixture(t, rel, &prevRel, makeSampleIdentity(t, rel), makeFollowupChanges(t, rel, prevRel, prevSHA, withRecord))
				v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
				err := exportWith(context.Background(), Request{
					Rel:              rel,
					WorkDir:          fx.workDir,
					SignedReleaseDir: fx.signedReleaseDir,
					OutDir:           fx.outDir,
				}, v, nil)
				require.NoError(t, err)

				gotExportManifest, err := os.ReadFile(filepath.Join(fx.outDir, ExportManifestFilename))
				require.NoError(t, err)
				wantGolden := fmt.Sprintf(
					`{"corpus_kind":"frameworks","files":{"changes.jsonl":{"sha256":"%s","size":%d},"identity.jsonl":{"sha256":"%s","size":%d}},"kind":"trachuan.frameworks-export","previous":{"identity_sha256":"%s","rel":"%s"},"rel":"%s","version":1}`,
					shaHex(fx.changesBytes), len(fx.changesBytes), shaHex(fx.identityBytes), len(fx.identityBytes), prevSHA, prevRel, rel,
				)
				require.Equal(t, wantGolden, string(gotExportManifest))
				assertNoStagingDirs(t, filepath.Dir(fx.outDir))
			})
		}
	})
}

func TestExport_CopiesVerifiedBuffersEvenIfSourceFilesSwapped(t *testing.T) {
	requireOCRFS(t)
	rel := "20990101"
	fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
	verifiedManifest := []byte(`{"verified":"manifest-exact-buffer"}`)
	verifiedBundle := []byte(`{"verified":"bundle-exact-buffer"}`)

	v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, verifiedManifest, verifiedBundle, func() {
		require.NoError(t, os.WriteFile(filepath.Join(fx.signedReleaseDir, "manifest.json"), []byte(`{"swapped":"after-verify"}`), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(fx.signedReleaseDir, "manifest.sigstore.json"), []byte(`{"swapped":"bundle-after-verify"}`), 0600))
	})
	err := exportWith(context.Background(), Request{
		Rel:              rel,
		WorkDir:          fx.workDir,
		SignedReleaseDir: fx.signedReleaseDir,
		OutDir:           fx.outDir,
	}, v, nil)
	require.NoError(t, err)

	gotRelM, err := os.ReadFile(filepath.Join(fx.outDir, ReleaseManifestFilename))
	require.NoError(t, err)
	require.Equal(t, verifiedManifest, gotRelM)
	gotBundle, err := os.ReadFile(filepath.Join(fx.outDir, ReleaseSigstoreFilename))
	require.NoError(t, err)
	require.Equal(t, verifiedBundle, gotBundle)
}

func TestExport_DefaultVerifierFailsStatically(t *testing.T) {
	requireOCRFS(t)
	rel := "20990101"
	fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
	err := Export(context.Background(), Request{
		Rel:              rel,
		WorkDir:          fx.workDir,
		SignedReleaseDir: fx.signedReleaseDir,
		OutDir:           fx.outDir,
	})
	require.EqualError(t, err, "verify signed release failed")
	_, statErr := os.Lstat(fx.outDir)
	require.ErrorIs(t, statErr, os.ErrNotExist)
	assertNoStagingDirs(t, filepath.Dir(fx.outDir))
}

func TestExport_SafetyCheckFailedStaticError(t *testing.T) {
	rel := "20990101"
	fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
	blocker := filepath.Join(fx.base, "not-a-directory-segment")
	require.NoError(t, os.WriteFile(blocker, []byte("file"), 0600))

	err := exportWith(context.Background(), Request{
		Rel:              rel,
		WorkDir:          filepath.Join(blocker, "work"),
		SignedReleaseDir: fx.signedReleaseDir,
		OutDir:           fx.outDir,
	}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil), nil)
	require.EqualError(t, err, "work directory safety check failed")
	require.NotContains(t, err.Error(), "not-a-directory-segment")
	require.NotContains(t, err.Error(), fx.base)
	_, statErr := os.Lstat(fx.outDir)
	require.ErrorIs(t, statErr, os.ErrNotExist)
	assertNoStagingDirs(t, filepath.Dir(fx.outDir))
}

func TestExport_RefusalsLeaveNoPartialOutputAndLeakNoValues(t *testing.T) {
	requireOCRFS(t)
	secretMarker := "SENSITIVE_RECORD_MARKER_77412"

	tests := []struct {
		name      string
		wantErr   string
		forbidStr []string
		setup     func(t *testing.T) (Request, verifierFunc)
	}{
		{
			name:    "tampered signed release manifest bytes",
			wantErr: "verify signed release failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				tampered := bytes.Replace(fx.manifestBytes, []byte(`"quality_pass":true`), []byte(`"quality_pass":false`), 1)
				require.NoError(t, os.WriteFile(filepath.Join(fx.signedReleaseDir, "manifest.json"), tampered, 0600))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "tampered signed release bundle bytes",
			wantErr: "verify signed release failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				require.NoError(t, os.WriteFile(filepath.Join(fx.signedReleaseDir, "manifest.sigstore.json"), []byte(`{"mediaType":"tampered"}`), 0600))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "valid signature for a different release",
			wantErr: "verify signed release failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				otherRel := "20990109"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				otherDir := filepath.Join(fx.workDir, "release-inputs", "frameworks-"+otherRel)
				otherManifest := makeVerifiedManifest(otherRel, nil, shaHex(fx.identityBytes), shaHex(fx.changesBytes))
				otherMB, otherBB := signManifestPair(t, otherDir, otherManifest)
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: otherDir, OutDir: fx.outDir}, fakeVerifier(otherMB, otherBB, nil, nil, nil)
			},
		},
		{
			name:    "mutated identity sidecar bytes",
			wantErr: "identity digest mismatch",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				require.NoError(t, os.WriteFile(filepath.Join(fx.workDir, rel, "evaluate", IdentityFilename), []byte(secretMarker+"\n"), 0600))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "mutated changes sidecar bytes",
			wantErr: "changes digest mismatch",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				require.NoError(t, os.WriteFile(filepath.Join(fx.workDir, rel, "evaluate", ChangesFilename), []byte(secretMarker+"\n"), 0600))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "wrong predecessor between release manifest and changes header",
			wantErr: "predecessor mismatch between signed manifest and changes header",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990102"
				manifestPrev := "20990101"
				changes := makeFollowupChanges(t, rel, "20990103", strings.Repeat("e", 64), false)
				fx := setupFixture(t, rel, &manifestPrev, makeSampleIdentity(t, rel), changes)
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "missing predecessor in changes header when manifest names one",
			wantErr: "missing predecessor in changes header",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990102"
				manifestPrev := "20990101"
				fx := setupFixture(t, rel, &manifestPrev, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "unexpected predecessor in changes header when manifest is baseline",
			wantErr: "unexpected predecessor in changes header",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990102"
				changes := makeFollowupChanges(t, rel, "20990101", strings.Repeat("e", 64), false)
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), changes)
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "unknown identity format version",
			wantErr: "unsupported identity format version",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				badID := []byte(`{"kind":"header","law_basis":{},"rel":"20990101","version":2}` + "\n")
				fx := setupFixture(t, rel, nil, badID, makeBaselineChanges(t, rel))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "unknown changes format version",
			wantErr: "unsupported changes format version",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				badCh := []byte(`{"baseline":true,"kind":"header","previous":null,"rel":"20990101","version":2}` + "\n")
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), badCh)
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "unknown identity kind does not leak record value",
			wantErr: "identity schema validation failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				badID := []byte(`{"kind":"header","law_basis":{},"rel":"20990101","version":1}` + "\n" + `{"kind":"` + secretMarker + `"}` + "\n")
				fx := setupFixture(t, rel, nil, badID, makeBaselineChanges(t, rel))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "identity schema defect with marker in citation passes digest check and does not leak",
			wantErr: "identity schema validation failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				badID := strings.Join([]string{
					`{"kind":"header","law_basis":{},"rel":"20990101","version":1}`,
					`{"amends":null,"control_kind":"control","id":{"citation":"` + secretMarker + `","code":"fw-a","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"title":{"terms":"pending","value":"v"}}`,
				}, "\n") + "\n"
				fx := setupFixture(t, rel, nil, []byte(badID), makeBaselineChanges(t, rel))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "identity schema defect with marker in title passes digest check and does not leak",
			wantErr: "identity schema validation failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				badID := strings.Join([]string{
					`{"kind":"header","law_basis":{},"rel":"20990101","version":1}`,
					`{"amends":null,"control_kind":"control","id":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"control","ordinal":1,"parent":null,"status":"active","supersedes":null,"title":{"terms":"approved","value":"` + secretMarker + `"}}`,
					`{"access":"licensed","amends":null,"id":{"code":"fw-a","version":"1.0"},"kind":"version","language":"en","licence_kind":"proprietary","licence_url":null,"name":"A","ordinal":1,"publisher":"Pub","released":null,"supersedes":null}`, //nolint:misspell // Wire format uses design field names.
				}, "\n") + "\n"
				fx := setupFixture(t, rel, nil, []byte(badID), makeBaselineChanges(t, rel))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "identity schema defect with marker in edge evidence passes digest check and does not leak",
			wantErr: "identity schema validation failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				badID := strings.Join([]string{
					`{"kind":"header","law_basis":{},"rel":"20990101","version":1}`,
					`{"edge_kind":"cross_version","evidence":"` + secretMarker + `","from":{"citation":"A-1","code":"fw-a","version":"1.0"},"kind":"edge","relation":"related","resolved":true,"source":"invented","to":{"citation":"B-1","code":"fw-b","version":"1.0"}}`,
					`{"access":"licensed","amends":null,"id":{"code":"fw-a","version":"1.0"},"kind":"version","language":"en","licence_kind":"proprietary","licence_url":null,"name":"A","ordinal":1,"publisher":"Pub","released":null,"supersedes":null}`, //nolint:misspell // Wire format uses design field names.
					`{"access":"free","amends":null,"id":{"code":"fw-b","version":"1.0"},"kind":"version","language":"en","licence_kind":"cc0","licence_url":null,"name":"B","ordinal":2,"publisher":"Pub","released":null,"supersedes":null}`,             //nolint:misspell // Wire format uses design field names.
				}, "\n") + "\n"
				fx := setupFixture(t, rel, nil, []byte(badID), makeBaselineChanges(t, rel))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "changes schema defect with marker in citation passes digest check and does not leak",
			wantErr: "changes schema validation failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990102"
				prev := "20990101"
				badCh := strings.Join([]string{
					`{"baseline":false,"kind":"header","previous":{"identity_sha256":"` + strings.Repeat("e", 64) + `","rel":"20990101"},"rel":"20990102","version":1}`,
					`{"id":{"citation":"` + secretMarker + `","code":"fw-a","version":"1.0"},"kind":"control_added"}`,
					`{"id":{"citation":"` + secretMarker + `","code":"fw-a","version":"1.0"},"kind":"control_removed"}`,
				}, "\n") + "\n"
				fx := setupFixture(t, rel, &prev, makeSampleIdentity(t, rel), []byte(badCh))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "unknown changes kind does not leak record value",
			wantErr: "changes schema validation failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990102"
				prev := "20990101"
				badCh := []byte(`{"baseline":false,"kind":"header","previous":{"identity_sha256":"` + strings.Repeat("e", 64) + `","rel":"20990101"},"rel":"20990102","version":1}` + "\n" + `{"kind":"` + secretMarker + `"}` + "\n")
				fx := setupFixture(t, rel, &prev, makeSampleIdentity(t, rel), badCh)
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "verifier error text does not leak input content",
			wantErr: "verify signed release failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				v := func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
					return nil, errors.New("signature for 20990109 " + secretMarker)
				}
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, v
			},
		},
		{
			name:    "identity header rel differs from requested rel",
			wantErr: "identity header release mismatch",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, "20990109"), makeBaselineChanges(t, rel))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "changes header rel differs from requested rel",
			wantErr: "changes header release mismatch",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, "20990109"))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "extra file in signed release directory",
			wantErr: "extra entry in signed release directory",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				require.NoError(t, os.WriteFile(filepath.Join(fx.signedReleaseDir, "corpus.dump"), []byte("dump"), 0600))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "missing sigstore bundle in signed release directory",
			wantErr: "missing entry in signed release directory",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				require.NoError(t, os.Remove(filepath.Join(fx.signedReleaseDir, "manifest.sigstore.json")))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "symlinked signed release manifest",
			wantErr: "open manifest.json failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				realPath := filepath.Join(fx.base, "real-manifest.json")
				require.NoError(t, os.Rename(filepath.Join(fx.signedReleaseDir, "manifest.json"), realPath))
				require.NoError(t, os.Symlink(realPath, filepath.Join(fx.signedReleaseDir, "manifest.json")))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "symlinked identity file in evaluate directory",
			wantErr: "open identity.jsonl failed",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				realPath := filepath.Join(fx.base, "real-identity.jsonl")
				evalID := filepath.Join(fx.workDir, rel, "evaluate", IdentityFilename)
				require.NoError(t, os.Rename(evalID, realPath))
				require.NoError(t, os.Symlink(realPath, evalID))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "symlinked evaluate directory",
			wantErr: "evaluate directory must not contain symlinks",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				evalDir := filepath.Join(fx.workDir, rel, "evaluate")
				moved := filepath.Join(fx.base, "moved-evaluate")
				require.NoError(t, os.Rename(evalDir, moved))
				require.NoError(t, os.Symlink(moved, evalDir))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "FIFO for identity file",
			wantErr: "identity.jsonl must be a regular file owned by current user",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				evalID := filepath.Join(fx.workDir, rel, "evaluate", IdentityFilename)
				require.NoError(t, os.Remove(evalID))
				require.NoError(t, unix.Mkfifo(evalID, 0600))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "output directory already exists",
			wantErr: "output already exists or cannot be checked",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				require.NoError(t, os.Mkdir(fx.outDir, 0700))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "dangling symlink at output path",
			wantErr: "output already exists or cannot be checked",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				require.NoError(t, os.Symlink(filepath.Join(fx.base, "missing-target"), fx.outDir))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "output parent is a symlink",
			wantErr: "unsafe directory path",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				realParent := filepath.Join(fx.base, "real-out-parent")
				require.NoError(t, os.Mkdir(realParent, 0700))
				linkParent := filepath.Join(fx.base, "link-out-parent")
				require.NoError(t, os.Symlink(realParent, linkParent))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: filepath.Join(linkParent, "bundle")}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:      "work directory in sync folder refused with static label",
			wantErr:   "work directory sync folder refused",
			forbidStr: []string{"Dropbox", "/home"},
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				syncWork := filepath.Join(fx.base, "home", "Dropbox", "work")
				require.NoError(t, os.MkdirAll(filepath.Join(syncWork, rel, "evaluate"), 0700))
				return Request{Rel: rel, WorkDir: syncWork, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:      "signed release directory in sync folder refused with static label",
			wantErr:   "signed release directory sync folder refused",
			forbidStr: []string{"Dropbox", "/home"},
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				syncSigned := filepath.Join(fx.base, "home", "Dropbox", "signed")
				require.NoError(t, os.MkdirAll(syncSigned, 0700))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: syncSigned, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "missing work dir",
			wantErr: "FRAMEWORKS_WORK_DIR is required",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				return Request{Rel: rel, WorkDir: "", SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "relative out dir",
			wantErr: "output path must be absolute and clean",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: "relative/out"}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "oversized signed release manifest",
			wantErr: "invalid manifest.json size",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				require.NoError(t, os.WriteFile(filepath.Join(fx.signedReleaseDir, "manifest.json"), bytes.Repeat([]byte(" "), int(MaxManifestBytes)+1), 0600))
				return Request{Rel: rel, WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
		{
			name:    "invalid release format",
			wantErr: "invalid frameworks release",
			setup: func(t *testing.T) (Request, verifierFunc) {
				rel := "20990101"
				fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
				return Request{Rel: "20990230", WorkDir: fx.workDir, SignedReleaseDir: fx.signedReleaseDir, OutDir: fx.outDir}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, v := tc.setup(t)
			existedBefore := false
			if _, statErr := os.Lstat(req.OutDir); statErr == nil {
				existedBefore = true
			}
			err := exportWith(context.Background(), req, v, nil)
			require.EqualError(t, err, tc.wantErr)
			require.NotContains(t, err.Error(), secretMarker)
			for _, forbidden := range tc.forbidStr {
				require.NotContains(t, err.Error(), forbidden)
			}
			if filepath.IsAbs(req.OutDir) {
				if !existedBefore {
					_, statErr := os.Lstat(req.OutDir)
					require.ErrorIs(t, statErr, os.ErrNotExist)
				}
				assertNoStagingDirs(t, filepath.Dir(req.OutDir))
			}
		})
	}
}

func TestExtractSignedMetadata_Refusals(t *testing.T) {
	idHash := strings.Repeat("a", 64)
	chHash := strings.Repeat("b", 64)
	prevRel := "20990101"
	rel := "20990102"

	validResult := func() *releaseverify.Result {
		mb := []byte(`{"synthetic":"manifest"}`)
		bb := []byte(`{"synthetic":"bundle"}`)
		return &releaseverify.Result{
			Manifest:      makeVerifiedManifest(rel, &prevRel, idHash, chHash),
			ManifestBytes: mb,
			BundleBytes:   bb,
			SHA256:        shaHex(mb),
		}
	}

	_, err := extractSignedMetadata(validResult(), rel)
	require.NoError(t, err)

	tests := []struct {
		name    string
		mutate  func(*releaseverify.Result) *releaseverify.Result
		wantErr string
	}{
		{
			name:    "nil result",
			mutate:  func(*releaseverify.Result) *releaseverify.Result { return nil },
			wantErr: "missing verified signed manifest",
		},
		{
			name:    "nil manifest map",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { r.Manifest = nil; return r },
			wantErr: "missing verified signed manifest",
		},
		{
			name:    "empty manifest bytes",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { r.ManifestBytes = nil; return r },
			wantErr: "invalid verified manifest size",
		},
		{
			name: "oversized manifest bytes",
			mutate: func(r *releaseverify.Result) *releaseverify.Result {
				r.ManifestBytes = make([]byte, MaxManifestBytes+1)
				return r
			},
			wantErr: "invalid verified manifest size",
		},
		{
			name:    "empty bundle bytes",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { r.BundleBytes = nil; return r },
			wantErr: "invalid verified bundle size",
		},
		{
			name: "oversized bundle bytes",
			mutate: func(r *releaseverify.Result) *releaseverify.Result {
				r.BundleBytes = make([]byte, MaxBundleBytes+1)
				return r
			},
			wantErr: "invalid verified bundle size",
		},
		{
			name:    "manifest digest mismatch",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { r.SHA256 = strings.Repeat("0", 64); return r },
			wantErr: "verified manifest digest mismatch",
		},
		{
			name:    "wrong signed kind",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["kind"] = "trachuan.other"; return r },
			wantErr: "invalid signed manifest identity",
		},
		{
			name: "wrong signed version",
			mutate: func(r *releaseverify.Result) *releaseverify.Result {
				r.Manifest["version"] = json.Number("2")
				return r
			},
			wantErr: "invalid signed manifest identity",
		},
		{
			name:    "wrong signed corpus_kind",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["corpus_kind"] = "law"; return r },
			wantErr: "invalid signed manifest identity",
		},
		{
			name:    "signed release mismatch",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["rel"] = "20990109"; return r },
			wantErr: "signed manifest release mismatch",
		},
		{
			name:    "missing previous key",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { delete(r.Manifest, "previous"); return r },
			wantErr: "signed manifest missing previous",
		},
		{
			name:    "invalid previous date",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["previous"] = "20990230"; return r },
			wantErr: "invalid signed manifest previous",
		},
		{
			name:    "previous equals rel",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["previous"] = rel; return r },
			wantErr: "invalid signed manifest previous",
		},
		{
			name:    "non-string previous",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["previous"] = 123; return r },
			wantErr: "invalid signed manifest previous",
		},
		{
			name:    "missing report object",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { delete(r.Manifest, "report"); return r },
			wantErr: "signed manifest missing report",
		},
		{
			name: "report quality_pass false",
			mutate: func(r *releaseverify.Result) *releaseverify.Result {
				r.Manifest["report"].(map[string]any)["quality_pass"] = false
				return r
			},
			wantErr: "signed manifest report did not pass",
		},
		{
			name:    "missing downstream object",
			mutate:  func(r *releaseverify.Result) *releaseverify.Result { delete(r.Manifest, "downstream"); return r },
			wantErr: "signed manifest missing downstream",
		},
		{
			name: "downstream version 2",
			mutate: func(r *releaseverify.Result) *releaseverify.Result {
				r.Manifest["downstream"].(map[string]any)["version"] = json.Number("2")
				return r
			},
			wantErr: "unsupported signed manifest downstream version",
		},
		{
			name: "non-hex identity_sha256",
			mutate: func(r *releaseverify.Result) *releaseverify.Result {
				r.Manifest["downstream"].(map[string]any)["identity_sha256"] = strings.Repeat("z", 64)
				return r
			},
			wantErr: "invalid signed manifest identity digest",
		},
		{
			name: "uppercase identity_sha256",
			mutate: func(r *releaseverify.Result) *releaseverify.Result {
				r.Manifest["downstream"].(map[string]any)["identity_sha256"] = strings.Repeat("A", 64)
				return r
			},
			wantErr: "invalid signed manifest identity digest",
		},
		{
			name: "non-hex changes_sha256",
			mutate: func(r *releaseverify.Result) *releaseverify.Result {
				r.Manifest["downstream"].(map[string]any)["changes_sha256"] = "not-a-digest"
				return r
			},
			wantErr: "invalid signed manifest changes digest",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, extractErr := extractSignedMetadata(tc.mutate(validResult()), rel)
			require.EqualError(t, extractErr, tc.wantErr)
		})
	}
}

func TestExport_OverlapRefusals(t *testing.T) {
	requireOCRFS(t)
	rel := "20990101"

	t.Run("inside work directory under another rel", func(t *testing.T) {
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		otherRelDir := filepath.Join(fx.workDir, "20990109")
		require.NoError(t, os.MkdirAll(otherRelDir, 0700))
		outDir := filepath.Join(otherRelDir, "bundle")

		err := exportWith(context.Background(), Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           outDir,
		}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil), nil)
		require.EqualError(t, err, "output path overlaps input directory")
		assertNoStagingDirs(t, otherRelDir)
	})

	t.Run("inside evaluate directory", func(t *testing.T) {
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		evalDir := filepath.Join(fx.workDir, rel, "evaluate")
		outDir := filepath.Join(evalDir, "bundle")

		err := exportWith(context.Background(), Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           outDir,
		}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil), nil)
		require.EqualError(t, err, "output path overlaps input directory")
		assertNoStagingDirs(t, evalDir)
	})

	t.Run("inside signed release directory", func(t *testing.T) {
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		outDir := filepath.Join(fx.signedReleaseDir, "nested")

		err := exportWith(context.Background(), Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           outDir,
		}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil), nil)
		require.EqualError(t, err, "output path overlaps input directory")
		assertNoStagingDirs(t, fx.signedReleaseDir)
	})

	t.Run("equal to work directory or signed release directory", func(t *testing.T) {
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		for _, target := range []string{fx.workDir, fx.signedReleaseDir} {
			err := exportWith(context.Background(), Request{
				Rel:              rel,
				WorkDir:          fx.workDir,
				SignedReleaseDir: fx.signedReleaseDir,
				OutDir:           target,
			}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil), nil)
			require.EqualError(t, err, "output path overlaps input directory")
			assertNoStagingDirs(t, filepath.Dir(target))
		}
	})

	t.Run("ancestor of input directory", func(t *testing.T) {
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		err := exportWith(context.Background(), Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           fx.base,
		}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil), nil)
		require.EqualError(t, err, "output path overlaps input directory")
		assertNoStagingDirs(t, filepath.Dir(fx.base))
	})

	t.Run("signed release directory outside work directory", func(t *testing.T) {
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		externalParent := filepath.Join(fx.base, "external-signed")
		externalSigned := filepath.Join(externalParent, "frameworks-"+rel)
		mb, bb := signManifestPair(t, externalSigned, fx.manifest)
		v := fakeVerifier(mb, bb, nil, nil, nil)

		cases := []struct {
			name   string
			outDir string
		}{
			{"inside external signed directory", filepath.Join(externalSigned, "nested")},
			{"equal to external signed directory", externalSigned},
			{"ancestor of external signed directory", externalParent},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := exportWith(context.Background(), Request{
					Rel:              rel,
					WorkDir:          fx.workDir,
					SignedReleaseDir: externalSigned,
					OutDir:           tc.outDir,
				}, v, nil)
				require.EqualError(t, err, "output path overlaps input directory")
				assertNoStagingDirs(t, filepath.Dir(tc.outDir))
			})
		}
	})

	t.Run("case-variant spelling on case-insensitive filesystem", func(t *testing.T) {
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		probe := filepath.Join(fx.base, "case-probe")
		require.NoError(t, os.Mkdir(probe, 0700))
		if _, err := os.Lstat(filepath.Join(fx.base, "CASE-PROBE")); err != nil {
			t.Skip("filesystem is case-sensitive")
		}
		for _, target := range []string{
			filepath.Join(fx.base, "WORK", "nested"),
			filepath.Join(fx.base, "WORK"),
		} {
			err := exportWith(context.Background(), Request{
				Rel:              rel,
				WorkDir:          fx.workDir,
				SignedReleaseDir: fx.signedReleaseDir,
				OutDir:           target,
			}, fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil), nil)
			require.EqualError(t, err, "output path overlaps input directory")
			assertNoStagingDirs(t, filepath.Dir(target))
		}
	})
}

func TestExport_DoesNotCopyOrLeakOtherRunFiles(t *testing.T) {
	requireOCRFS(t)
	rel := "20990101"
	secretMarker := "PRIVATE_RUN_SECRET_99114"
	fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
	require.NoError(t, os.MkdirAll(filepath.Join(fx.workDir, rel, "build"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(fx.workDir, rel, "build", "frameworks.dump"), []byte(secretMarker), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(fx.workDir, rel, "build", "build.json"), []byte(secretMarker), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(fx.workDir, rel, "evaluate", "report.json"), []byte(secretMarker), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(fx.workDir, rel, "evaluate", "manifest.json"), []byte(secretMarker), 0600))

	v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
	err := exportWith(context.Background(), Request{
		Rel:              rel,
		WorkDir:          fx.workDir,
		SignedReleaseDir: fx.signedReleaseDir,
		OutDir:           fx.outDir,
	}, v, nil)
	require.NoError(t, err)

	entries, err := os.ReadDir(fx.outDir)
	require.NoError(t, err)
	require.Len(t, entries, 5)
	for _, entry := range entries {
		data, readErr := os.ReadFile(filepath.Join(fx.outDir, entry.Name()))
		require.NoError(t, readErr)
		require.NotContains(t, string(data), secretMarker)
	}
}

func TestExport_StagingFailureRetryCleanupAndCancellation(t *testing.T) {
	requireOCRFS(t)
	t.Run("parent sync failure rolls back and retry succeeds", func(t *testing.T) {
		rel := "20990101"
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)
		req := Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           fx.outDir,
		}

		err := exportWith(context.Background(), req, v, func(s *staging) {
			s.syncParent = func(*os.File) error {
				return errors.New("injected parent sync failure")
			}
		})
		require.EqualError(t, err, "cannot sync output parent")
		_, statErr := os.Lstat(fx.outDir)
		require.ErrorIs(t, statErr, os.ErrNotExist)
		assertNoStagingDirs(t, filepath.Dir(fx.outDir))

		require.NoError(t, exportWith(context.Background(), req, v, nil))
		entries, readErr := os.ReadDir(fx.outDir)
		require.NoError(t, readErr)
		require.Len(t, entries, 5)
		assertNoStagingDirs(t, filepath.Dir(fx.outDir))
	})

	t.Run("concurrent output creation before rename refuses replacement and cleans staging", func(t *testing.T) {
		rel := "20990101"
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)

		err := exportWith(context.Background(), Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           fx.outDir,
		}, v, func(_ *staging) {
			require.NoError(t, os.Mkdir(fx.outDir, 0700))
			require.NoError(t, os.WriteFile(filepath.Join(fx.outDir, "existing.txt"), []byte("keep"), 0600))
		})
		require.EqualError(t, err, "cannot publish output directory")

		kept, readErr := os.ReadFile(filepath.Join(fx.outDir, "existing.txt"))
		require.NoError(t, readErr)
		require.Equal(t, []byte("keep"), kept)
		assertNoStagingDirs(t, filepath.Dir(fx.outDir))
	})

	t.Run("failed staging cleanup is joined into returned error", func(t *testing.T) {
		rel := "20990101"
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)

		var stageName string
		err := exportWith(context.Background(), Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           fx.outDir,
		}, v, func(s *staging) {
			stageName = s.name
			require.NoError(t, os.Mkdir(fx.outDir, 0700))
			s.removeEntries = func(int) error {
				return errors.New("injected cleanup failure")
			}
		})
		if stageName != "" {
			t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(filepath.Dir(fx.outDir), stageName)) })
		}
		require.ErrorContains(t, err, "cannot publish output directory")
		require.ErrorContains(t, err, "staging cleanup failed")
	})

	t.Run("cancelled context before creating staging publishes nothing and leaves no staging", func(t *testing.T) {
		rel := "20990101"
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		ctx, cancel := context.WithCancel(context.Background())
		v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, cancel)

		err := exportWith(ctx, Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           fx.outDir,
		}, v, func(*staging) {
			t.Fatal("staging must not be created after cancellation")
		})
		require.EqualError(t, err, "export cancelled")
		_, statErr := os.Lstat(fx.outDir)
		require.ErrorIs(t, statErr, os.ErrNotExist)
		assertNoStagingDirs(t, filepath.Dir(fx.outDir))
	})

	t.Run("cancelled context right before publish rename publishes nothing and cleans staging", func(t *testing.T) {
		rel := "20990101"
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		ctx, cancel := context.WithCancel(context.Background())
		v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)

		err := exportWith(ctx, Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           fx.outDir,
		}, v, func(*staging) {
			cancel()
		})
		require.EqualError(t, err, "export cancelled")
		_, statErr := os.Lstat(fx.outDir)
		require.ErrorIs(t, statErr, os.ErrNotExist)
		assertNoStagingDirs(t, filepath.Dir(fx.outDir))
	})

	t.Run("write failure before all five files exist cleans up partial staging", func(t *testing.T) {
		rel := "20990101"
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)

		err := exportWith(context.Background(), Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           fx.outDir,
		}, v, func(s *staging) {
			fd, openErr := unix.Openat(int(s.dir.Fd()), ChangesFilename, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
			require.NoError(t, openErr)
			require.NoError(t, unix.Close(fd))
		})
		require.EqualError(t, err, "cannot create staged file")
		_, statErr := os.Lstat(fx.outDir)
		require.ErrorIs(t, statErr, os.ErrNotExist)
		assertNoStagingDirs(t, filepath.Dir(fx.outDir))
	})

	t.Run("parent sync and withdrawal both fail reports published output error", func(t *testing.T) {
		rel := "20990101"
		fx := setupFixture(t, rel, nil, makeSampleIdentity(t, rel), makeBaselineChanges(t, rel))
		v := fakeVerifier(fx.manifestBytes, fx.bundleBytes, nil, nil, nil)

		err := exportWith(context.Background(), Request{
			Rel:              rel,
			WorkDir:          fx.workDir,
			SignedReleaseDir: fx.signedReleaseDir,
			OutDir:           fx.outDir,
		}, v, func(s *staging) {
			s.syncParent = func(*os.File) error {
				return errors.New("injected parent sync failure")
			}
			s.withdraw = func(int, string, string) error {
				return errors.New("injected withdraw failure")
			}
		})
		require.ErrorContains(t, err, "output published but parent sync failed")
		require.ErrorContains(t, err, "cannot withdraw published directory")
		require.NotContains(t, err.Error(), "staging cleanup failed")
		require.DirExists(t, fx.outDir)
		assertNoStagingDirs(t, filepath.Dir(fx.outDir))
	})
}
