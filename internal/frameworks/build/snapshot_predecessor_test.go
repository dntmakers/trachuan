package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/releaseverify"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

type predecessorFixture struct {
	rel       string
	report    []byte
	identity  []byte
	manifest  []byte
	bundle    []byte
	pairDir   string
	verifiedM []byte
	verifiedB []byte
}

func makeIdentityBytes(t *testing.T, rel string) []byte {
	t.Helper()
	var buf bytes.Buffer
	err := downstream.WriteIdentity(&buf, downstream.Identity{
		Header: downstream.IdentityHeader{
			Version:  downstream.FormatVersion,
			Rel:      rel,
			LawBasis: map[string]string{},
		},
	})
	require.NoError(t, err)
	return buf.Bytes()
}

func stagePredecessor(t *testing.T, source, work, rel string) predecessorFixture {
	t.Helper()
	report := []byte(`{"version":1,"rel":"` + rel + `","quality_pass":true,"cases":[]}`)
	identity := makeIdentityBytes(t, rel)
	manifestBytes := []byte(`{"rel":"` + rel + `","synthetic":"manifest"}`)
	bundleBytes := []byte(`{"synthetic":"bundle"}`)
	require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-report.json"), report, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-identity.jsonl"), identity, 0600))
	pairDir := filepath.Join(work, "release-inputs", "frameworks-"+rel)
	require.NoError(t, os.MkdirAll(pairDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(pairDir, "manifest.json"), manifestBytes, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(pairDir, "manifest.sigstore.json"), bundleBytes, 0600))
	return predecessorFixture{
		rel:       rel,
		report:    report,
		identity:  identity,
		manifest:  manifestBytes,
		bundle:    bundleBytes,
		pairDir:   pairDir,
		verifiedM: manifestBytes,
		verifiedB: bundleBytes,
	}
}

func fakePredecessorManifest(rel, reportSHA, identitySHA string) releaseverify.Manifest {
	return releaseverify.Manifest{
		"rel": rel,
		"report": map[string]any{
			"sha256":       reportSHA,
			"quality_pass": true,
		},
		"downstream": map[string]any{
			"version":         json.Number("1"),
			"identity_sha256": identitySHA,
			"changes_sha256":  strings.Repeat("0", 64),
		},
	}
}

func fakePredecessorVerifier(t *testing.T, expectedRel string, m releaseverify.Manifest, manifestOut, bundleOut []byte, calls *int) predecessorVerifier {
	t.Helper()
	return func(_ context.Context, kind releaseverify.Kind, country, rel string, gotManifest, gotBundle []byte) (*releaseverify.Result, error) {
		if calls != nil {
			*calls++
		}
		if kind != releaseverify.Frameworks || country != "" {
			return nil, errors.New("unexpected release kind or country")
		}
		if rel != expectedRel {
			return nil, errors.New("wrong release verified")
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
			Manifest:      m,
			ManifestBytes: mb,
			BundleBytes:   bb,
			SHA256:        digest(mb),
		}, nil
	}
}

func TestDefaultPredecessorVerifier_IsReleaseVerify(t *testing.T) {
	resolved := resolvePredecessorVerifier(nil)
	require.NotNil(t, resolved)
	require.Equal(t, reflect.ValueOf(releaseverify.Verify).Pointer(), reflect.ValueOf(resolved).Pointer())
}

func TestSnapshotPredecessor_BootstrapLeavesKeysNull(t *testing.T) {
	work := fixture(t)
	source, _, err := prepare()
	require.NoError(t, err)
	base := filepath.Join(work, "20990102")
	require.NoError(t, os.MkdirAll(base, 0700))
	base, err = checkedDir(base)
	require.NoError(t, err)
	calls := 0
	opts := RunOptions{
		OCRCapture: &fakeCapture{},
		verifyPredecessor: func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			calls++
			return nil, errors.New("must not verify on bootstrap")
		},
	}
	request := DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990102"}
	require.NoError(t, runStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
	require.Zero(t, calls)
	snap := snapshotManifestMap(t, base)
	inputs := snap["inputs"].(map[string]any)
	outputs := snap["outputs"].(map[string]any)
	for _, key := range []string{previousReportInput, previousIdentityInput, previousManifestInput, previousSigstoreInput} {
		value, bound := inputs[key]
		require.True(t, bound, key)
		require.Nil(t, value, key)
		require.NotContains(t, outputs, key)
		require.NoFileExists(t, filepath.Join(base, "snapshot", filepath.FromSlash(key)))
	}
}

func TestSnapshotPredecessor_FreezesExactVerifiedBytesAndResumes(t *testing.T) {
	fixture(t)
	source, checkedWork, err := prepare()
	require.NoError(t, err)
	pred := stagePredecessor(t, source, checkedWork, "20990101")
	verifiedManifest := []byte(`{"verified":"manifest-buffer"}`)
	verifiedBundle := []byte(`{"verified":"bundle-buffer"}`)
	calls := 0
	m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
	opts := RunOptions{
		OCRCapture:        &fakeCapture{},
		verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, verifiedManifest, verifiedBundle, &calls),
	}
	base := filepath.Join(checkedWork, "20990102")
	require.NoError(t, os.MkdirAll(base, 0700))
	request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990102"}
	require.NoError(t, runStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
	require.Equal(t, 1, calls)

	snap := snapshotManifestMap(t, base)
	inputs := snap["inputs"].(map[string]any)
	outputs := snap["outputs"].(map[string]any)
	expected := map[string][]byte{
		previousReportInput:   pred.report,
		previousIdentityInput: pred.identity,
		previousManifestInput: verifiedManifest,
		previousSigstoreInput: verifiedBundle,
	}
	for key, want := range expected {
		require.Equal(t, digest(want), inputs[key], key)
		require.Equal(t, digest(want), outputs[key], key)
		got, readErr := os.ReadFile(filepath.Join(base, "snapshot", filepath.FromSlash(key)))
		require.NoError(t, readErr, key)
		require.Equal(t, want, got, key)
	}

	require.NoError(t, os.RemoveAll(filepath.Join(checkedWork, "release-inputs")))
	require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-identity.jsonl"), []byte("changed staged identity\n"), 0600))
	var out bytes.Buffer
	require.NoError(t, runStep(context.Background(), base, "snapshot", request, source, &out, nil, nil, opts))
	require.Contains(t, out.String(), "snapshot skipped")
	require.Equal(t, 1, calls)

	require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "trachuan", "previous-identity.jsonl"), []byte("mutated frozen identity\n"), 0600))
	err = runStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts)
	require.ErrorContains(t, err, "snapshot input changed")
}

func TestSnapshotPredecessor_RefusalsLeaveNoSnapshotAndLeakNoContent(t *testing.T) {
	secretMarker := "SENSITIVE_PRIVATE_MARKER_98765"
	tests := []struct {
		name  string
		setup func(t *testing.T, source, work string) predecessorVerifier
	}{
		{
			name: "identity without report",
			setup: func(t *testing.T, source, _ string) predecessorVerifier {
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-identity.jsonl"), makeIdentityBytes(t, "20990101"), 0600))
				return func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
					return nil, errors.New("must not verify")
				}
			},
		},
		{
			name: "report without identity",
			setup: func(t *testing.T, source, _ string) predecessorVerifier {
				report := []byte(`{"version":1,"rel":"20990101","quality_pass":true,"cases":[]}`)
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-report.json"), report, 0600))
				return func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
					return nil, errors.New("must not verify")
				}
			},
		},
		{
			name: "missing pair directory",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.RemoveAll(pred.pairDir))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "extra file in pair directory",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.WriteFile(filepath.Join(pred.pairDir, "extra.txt"), []byte("extra"), 0600))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "missing sigstore bundle in pair directory",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.Remove(filepath.Join(pred.pairDir, "manifest.sigstore.json")))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "symlinked pair file",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				target := filepath.Join(work, "real-manifest.json")
				require.NoError(t, os.Rename(filepath.Join(pred.pairDir, "manifest.json"), target))
				require.NoError(t, os.Symlink(target, filepath.Join(pred.pairDir, "manifest.json")))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "symlinked pair directory",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				moved := filepath.Join(work, "moved-pair")
				require.NoError(t, os.Rename(pred.pairDir, moved))
				require.NoError(t, os.Symlink(moved, pred.pairDir))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "FIFO in pair directory",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				manifestPath := filepath.Join(pred.pairDir, "manifest.json")
				require.NoError(t, os.Remove(manifestPath))
				require.NoError(t, unix.Mkfifo(manifestPath, 0600))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "oversized manifest in pair directory",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.WriteFile(filepath.Join(pred.pairDir, "manifest.json"), bytes.Repeat([]byte(" "), MaxPreviousManifestBytes+1), 0600))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "oversized sigstore bundle in pair directory",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.WriteFile(filepath.Join(pred.pairDir, "manifest.sigstore.json"), bytes.Repeat([]byte(" "), MaxPreviousSigstoreBytes+1), 0600))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "pair verified for another rel",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				m := fakePredecessorManifest("20990103", digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, nil)
			},
		},
		{
			name: "verifier rejects pair",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				stagePredecessor(t, source, work, "20990101")
				return func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
					return nil, errors.New("signature verification failed for " + secretMarker)
				}
			},
		},
		{
			name: "manifest without downstream",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				delete(m, "downstream")
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, nil)
			},
		},
		{
			name: "report digest mismatch",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				m := fakePredecessorManifest(pred.rel, strings.Repeat("a", 64), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, nil)
			},
		},
		{
			name: "identity digest mismatch",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				m := fakePredecessorManifest(pred.rel, digest(pred.report), strings.Repeat("b", 64))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, nil)
			},
		},
		{
			name: "identity header rel differs",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				otherIdentity := makeIdentityBytes(t, "20990103")
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-identity.jsonl"), otherIdentity, 0600))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(otherIdentity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, nil)
			},
		},
		{
			name: "malformed identity without leaking content",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				badIdentity := []byte(`{"kind":"` + secretMarker + `","version":1}` + "\n")
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-identity.jsonl"), badIdentity, 0600))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(badIdentity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, nil)
			},
		},
		{
			name: "malformed report without leaking content",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				badReport := []byte(`{"version":1,"rel":"20990101","quality_pass":true,"cases":"` + secretMarker + `"}`)
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-report.json"), badReport, 0600))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(badReport), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "invalid report rel date",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				badReport := []byte(`{"version":1,"rel":"20990230","quality_pass":true,"cases":[]}`)
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-report.json"), badReport, 0600))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(badReport), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "symlinked release-inputs directory",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				inputsDir := filepath.Join(work, "release-inputs")
				moved := filepath.Join(work, "moved-release-inputs")
				require.NoError(t, os.Rename(inputsDir, moved))
				require.NoError(t, os.Symlink(moved, inputsDir))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "report rel equals current release",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990102")
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
		{
			name: "symlinked staged identity",
			setup: func(t *testing.T, source, work string) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				realPath := filepath.Join(source, "trachuan", "real-identity.jsonl")
				require.NoError(t, os.Rename(filepath.Join(source, "trachuan", "previous-identity.jsonl"), realPath))
				require.NoError(t, os.Symlink(realPath, filepath.Join(source, "trachuan", "previous-identity.jsonl")))
				return fakePredecessorVerifier(t, pred.rel, fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity)), nil, nil, nil)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fixture(t)
			source, checkedWork, err := prepare()
			require.NoError(t, err)
			verifier := tc.setup(t, source, checkedWork)
			base := filepath.Join(checkedWork, "20990102")
			require.NoError(t, os.MkdirAll(base, 0700))
			opts := RunOptions{OCRCapture: &fakeCapture{}, verifyPredecessor: verifier}
			request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990102"}
			err = runStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts)
			require.Error(t, err)
			require.NotContains(t, err.Error(), secretMarker)
			require.NoDirExists(t, filepath.Join(base, "snapshot"))
		})
	}
}

func TestLegacySnapshots_AllowPreviousReportAlone(t *testing.T) {
	for _, pair := range []recipePair{{2, 5}, {3, 6}} {
		t.Run(pair.name(), func(t *testing.T) {
			fixture(t)
			source, checkedWork, err := prepare()
			require.NoError(t, err)
			previous := []byte(`{"version":1,"rel":"20990101","quality_pass":true,"cases":[]}`)
			require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-report.json"), previous, 0600))
			base := filepath.Join(checkedWork, "20990102")
			require.NoError(t, os.MkdirAll(base, 0700))
			opts := RunOptions{OCRCapture: &fakeCapture{}, recipePair: pair}
			request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990102"}
			require.NoError(t, runStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
			frozen, err := os.ReadFile(filepath.Join(base, "snapshot", "trachuan", "previous-report.json"))
			require.NoError(t, err)
			require.Equal(t, previous, frozen)
		})
	}
}

func (p recipePair) name() string {
	return strings.Join([]string{string(rune('0' + p.snapshot)), string(rune('0' + p.parse))}, "-")
}
