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

	"danny.vn/trachuan/internal/frameworks/parse"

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

func stagePairDir(t *testing.T, work, rel string) (string, []byte, []byte) {
	t.Helper()
	manifestBytes := []byte(`{"rel":"` + rel + `","synthetic":"manifest"}`)
	bundleBytes := []byte(`{"synthetic":"bundle"}`)
	pairDir := filepath.Join(work, "release-inputs", "frameworks-"+rel)
	require.NoError(t, os.MkdirAll(pairDir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(pairDir, "manifest.json"), manifestBytes, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(pairDir, "manifest.sigstore.json"), bundleBytes, 0600))
	return pairDir, manifestBytes, bundleBytes
}

func stagePredecessor(t *testing.T, source, work, rel string) predecessorFixture {
	t.Helper()
	report := []byte(`{"version":1,"rel":"` + rel + `","quality_pass":true,"cases":[]}`)
	identity := makeIdentityBytes(t, rel)
	require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-report.json"), report, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-identity.jsonl"), identity, 0600))
	pairDir, manifestBytes, bundleBytes := stagePairDir(t, work, rel)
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
		ParserTable: parse.Default(),
		OCRCapture:  &fakeCapture{},
		verifyPredecessor: func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
			calls++
			return nil, errors.New("must not verify on bootstrap")
		},
	}
	request := DatabaseRequest{RunID: "invented", WorkDir: work, Rel: "20990102"}
	require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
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
		ParserTable:       parse.Default(),
		OCRCapture:        &fakeCapture{},
		verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, verifiedManifest, verifiedBundle, &calls),
	}
	base := filepath.Join(checkedWork, "20990102")
	require.NoError(t, os.MkdirAll(base, 0700))
	request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990102"}
	require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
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
	require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &out, nil, nil, opts))
	require.Contains(t, out.String(), "snapshot skipped")
	require.Equal(t, 1, calls)

	require.NoError(t, os.WriteFile(filepath.Join(base, "snapshot", "trachuan", "previous-identity.jsonl"), []byte("mutated frozen identity\n"), 0600))
	err = testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts)
	require.ErrorContains(t, err, "snapshot input changed")
}

func TestSnapshotPredecessor_CurrentReleaseValidation(t *testing.T) {
	t.Run("staged predecessor with empty current release refused", func(t *testing.T) {
		fixture(t)
		source, checkedWork, err := prepare()
		require.NoError(t, err)
		pred := stagePredecessor(t, source, checkedWork, "20990101")
		calls := 0
		m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, nil, nil, &calls),
		}
		base := filepath.Join(checkedWork, "not-a-release")
		require.NoError(t, os.MkdirAll(base, 0700))
		request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork}
		err = testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "invalid current release for predecessor")
		require.Zero(t, calls)
		require.NoDirExists(t, filepath.Join(base, "snapshot"))
	})

	t.Run("staged predecessor with invalid current release refused", func(t *testing.T) {
		fixture(t)
		source, checkedWork, err := prepare()
		require.NoError(t, err)
		pred := stagePredecessor(t, source, checkedWork, "20990101")
		calls := 0
		m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, nil, nil, &calls),
		}
		base := filepath.Join(checkedWork, "20990230")
		require.NoError(t, os.MkdirAll(base, 0700))
		request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990230"}
		err = testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "invalid current release for predecessor")
		require.Zero(t, calls)
		require.NoDirExists(t, filepath.Join(base, "snapshot"))
	})

	t.Run("staged predecessor matching current release refused", func(t *testing.T) {
		fixture(t)
		source, checkedWork, err := prepare()
		require.NoError(t, err)
		pred := stagePredecessor(t, source, checkedWork, "20990102")
		calls := 0
		m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, nil, nil, &calls),
		}
		base := filepath.Join(checkedWork, "20990102")
		require.NoError(t, os.MkdirAll(base, 0700))
		request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990102"}
		err = testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts)
		require.ErrorContains(t, err, "previous report release equals current release")
		require.Zero(t, calls)
		require.NoDirExists(t, filepath.Join(base, "snapshot"))
	})

	t.Run("bootstrap with empty current release accepted", func(t *testing.T) {
		fixture(t)
		source, checkedWork, err := prepare()
		require.NoError(t, err)
		calls := 0
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			verifyPredecessor: fakePredecessorVerifier(t, "20990101", nil, nil, nil, &calls),
		}
		base := filepath.Join(checkedWork, "not-a-release")
		require.NoError(t, os.MkdirAll(base, 0700))
		request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork}
		require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
		require.Zero(t, calls)
		snap := snapshotManifestMap(t, base)
		inputs := snap["inputs"].(map[string]any)
		for _, key := range predecessorInputs() {
			require.Nil(t, inputs[key], key)
		}
	})

	t.Run("staged predecessor with valid distinct current release accepted", func(t *testing.T) {
		fixture(t)
		source, checkedWork, err := prepare()
		require.NoError(t, err)
		pred := stagePredecessor(t, source, checkedWork, "20990101")
		calls := 0
		m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
		opts := RunOptions{
			ParserTable:       parse.Default(),
			OCRCapture:        &fakeCapture{},
			verifyPredecessor: fakePredecessorVerifier(t, pred.rel, m, nil, nil, &calls),
		}
		base := filepath.Join(checkedWork, "20990102")
		require.NoError(t, os.MkdirAll(base, 0700))
		request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990102"}
		require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
		require.Equal(t, 1, calls)
		require.DirExists(t, filepath.Join(base, "snapshot"))
	})
}

func TestSnapshotPredecessor_RefusalsLeaveNoSnapshotAndLeakNoContent(t *testing.T) {
	secretMarker := "SENSITIVE_PRIVATE_MARKER_98765"
	tests := []struct {
		name      string
		wantErr   string
		wantCalls int
		setup     func(t *testing.T, source, work string, calls *int) predecessorVerifier
	}{
		{
			name:      "identity without report",
			wantErr:   "previous identity requires previous report",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.Remove(filepath.Join(source, "trachuan", "previous-report.json")))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "report without identity",
			wantErr:   "previous report requires previous identity",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.Remove(filepath.Join(source, "trachuan", "previous-identity.jsonl")))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "missing pair directory",
			wantErr:   "release pair directory missing",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.RemoveAll(pred.pairDir))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "extra file in pair directory",
			wantErr:   "extra entry in release pair directory",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.WriteFile(filepath.Join(pred.pairDir, "extra.txt"), []byte("extra"), 0600))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "missing sigstore bundle in pair directory",
			wantErr:   "missing entry in release pair directory",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.Remove(filepath.Join(pred.pairDir, "manifest.sigstore.json")))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "unexpected entry name in pair directory",
			wantErr:   "unexpected release pair entry",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.Rename(filepath.Join(pred.pairDir, "manifest.sigstore.json"), filepath.Join(pred.pairDir, "other.json")))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "symlinked pair file",
			wantErr:   "previous manifest must not be a symlink",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				target := filepath.Join(work, "real-manifest.json")
				require.NoError(t, os.Rename(filepath.Join(pred.pairDir, "manifest.json"), target))
				require.NoError(t, os.Symlink(target, filepath.Join(pred.pairDir, "manifest.json")))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "symlinked pair directory",
			wantErr:   "release pair directory must not be a symlink",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				moved := filepath.Join(work, "moved-pair")
				require.NoError(t, os.Rename(pred.pairDir, moved))
				require.NoError(t, os.Symlink(moved, pred.pairDir))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "symlinked release-inputs directory",
			wantErr:   "release inputs directory must not be a symlink",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				inputsDir := filepath.Join(work, "release-inputs")
				moved := filepath.Join(work, "moved-release-inputs")
				require.NoError(t, os.Rename(inputsDir, moved))
				require.NoError(t, os.Symlink(moved, inputsDir))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "FIFO in pair directory",
			wantErr:   "previous manifest is not a regular file",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				manifestPath := filepath.Join(pred.pairDir, "manifest.json")
				require.NoError(t, os.Remove(manifestPath))
				require.NoError(t, unix.Mkfifo(manifestPath, 0600))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "oversized manifest in pair directory",
			wantErr:   "previous manifest exceeds size limit",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.WriteFile(filepath.Join(pred.pairDir, "manifest.json"), bytes.Repeat([]byte(" "), MaxPreviousManifestBytes+1), 0600))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "oversized sigstore bundle in pair directory",
			wantErr:   "previous sigstore bundle exceeds size limit",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.WriteFile(filepath.Join(pred.pairDir, "manifest.sigstore.json"), bytes.Repeat([]byte(" "), MaxPreviousSigstoreBytes+1), 0600))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "empty manifest in pair directory",
			wantErr:   "empty previous manifest",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.WriteFile(filepath.Join(pred.pairDir, "manifest.json"), nil, 0600))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "pair verified for another rel",
			wantErr:   "verified previous manifest release mismatch",
			wantCalls: 1,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				m := fakePredecessorManifest("20990103", digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "verifier rejects pair",
			wantErr:   "verify previous release",
			wantCalls: 1,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				stagePredecessor(t, source, work, "20990101")
				return func(context.Context, releaseverify.Kind, string, string, []byte, []byte) (*releaseverify.Result, error) {
					*calls++
					return nil, errors.New("signature verification failed for " + secretMarker)
				}
			},
		},
		{
			name:      "manifest without downstream",
			wantErr:   "verified previous manifest missing downstream",
			wantCalls: 1,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				delete(m, "downstream")
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "manifest report quality_pass false",
			wantErr:   "verified previous report did not pass",
			wantCalls: 1,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				m["report"].(map[string]any)["quality_pass"] = false
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "report digest mismatch",
			wantErr:   "previous report digest mismatch",
			wantCalls: 1,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				m := fakePredecessorManifest(pred.rel, strings.Repeat("a", 64), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "identity digest mismatch",
			wantErr:   "previous identity digest mismatch",
			wantCalls: 1,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				m := fakePredecessorManifest(pred.rel, digest(pred.report), strings.Repeat("b", 64))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "identity header rel differs",
			wantErr:   "previous identity release mismatch",
			wantCalls: 1,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				otherIdentity := makeIdentityBytes(t, "20990103")
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-identity.jsonl"), otherIdentity, 0600))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(otherIdentity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "malformed identity without leaking content",
			wantErr:   "validate previous identity",
			wantCalls: 1,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				badIdentity := []byte(`{"kind":"` + secretMarker + `","version":1}` + "\n")
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-identity.jsonl"), badIdentity, 0600))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(badIdentity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "malformed report without leaking content",
			wantErr:   "decode previous report",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				badReport := []byte(`{"version":1,"rel":"20990101","quality_pass":true,"cases":"` + secretMarker + `"}`)
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-report.json"), badReport, 0600))
				m := fakePredecessorManifest(pred.rel, digest(badReport), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "invalid report rel date",
			wantErr:   "invalid previous report release",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				badRel := "20990230"
				badReport := []byte(`{"version":1,"rel":"` + badRel + `","quality_pass":true,"cases":[]}`)
				identity := makeIdentityBytes(t, "20990101")
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-report.json"), badReport, 0600))
				require.NoError(t, os.WriteFile(filepath.Join(source, "trachuan", "previous-identity.jsonl"), identity, 0600))
				stagePairDir(t, work, badRel)
				m := fakePredecessorManifest(badRel, digest(badReport), digest(identity))
				return fakePredecessorVerifier(t, badRel, m, nil, nil, calls)
			},
		},
		{
			name:      "report rel equals current release",
			wantErr:   "previous report release equals current release",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990102")
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "symlinked staged identity",
			wantErr:   "trachuan/previous-identity.jsonl must not be a symlink",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				realFile := filepath.Join(source, "trachuan", "real-identity.jsonl")
				require.NoError(t, os.Rename(filepath.Join(source, "trachuan", "previous-identity.jsonl"), realFile))
				require.NoError(t, os.Symlink(realFile, filepath.Join(source, "trachuan", "previous-identity.jsonl")))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "staged files under a symlinked directory",
			wantErr:   "trachuan/previous-report.json is reached through a symlink",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				require.NoError(t, os.Rename(filepath.Join(source, "trachuan"), filepath.Join(source, "moved")))
				require.NoError(t, os.Symlink("moved", filepath.Join(source, "trachuan")))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "symlinked staged report",
			wantErr:   "trachuan/previous-report.json must not be a symlink",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				realFile := filepath.Join(source, "trachuan", "real-report.json")
				require.NoError(t, os.Rename(filepath.Join(source, "trachuan", "previous-report.json"), realFile))
				require.NoError(t, os.Symlink(realFile, filepath.Join(source, "trachuan", "previous-report.json")))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "both staged files as symlinks",
			wantErr:   "trachuan/previous-report.json must not be a symlink",
			wantCalls: 0,
			setup: func(t *testing.T, source, work string, calls *int) predecessorVerifier {
				pred := stagePredecessor(t, source, work, "20990101")
				realReport := filepath.Join(source, "trachuan", "real-report.json")
				realIdentity := filepath.Join(source, "trachuan", "real-identity.jsonl")
				require.NoError(t, os.Rename(filepath.Join(source, "trachuan", "previous-report.json"), realReport))
				require.NoError(t, os.Rename(filepath.Join(source, "trachuan", "previous-identity.jsonl"), realIdentity))
				require.NoError(t, os.Symlink(realReport, filepath.Join(source, "trachuan", "previous-report.json")))
				require.NoError(t, os.Symlink(realIdentity, filepath.Join(source, "trachuan", "previous-identity.jsonl")))
				m := fakePredecessorManifest(pred.rel, digest(pred.report), digest(pred.identity))
				return fakePredecessorVerifier(t, pred.rel, m, nil, nil, calls)
			},
		},
		{
			name:      "dangling symlink for staged report",
			wantErr:   "trachuan/previous-report.json must not be a symlink",
			wantCalls: 0,
			setup: func(t *testing.T, source, _ string, calls *int) predecessorVerifier {
				require.NoError(t, os.Symlink(filepath.Join(source, "trachuan", "missing-report.json"), filepath.Join(source, "trachuan", "previous-report.json")))
				return fakePredecessorVerifier(t, "20990101", nil, nil, nil, calls)
			},
		},
		{
			name:      "dangling symlink for staged identity",
			wantErr:   "trachuan/previous-identity.jsonl must not be a symlink",
			wantCalls: 0,
			setup: func(t *testing.T, source, _ string, calls *int) predecessorVerifier {
				require.NoError(t, os.Symlink(filepath.Join(source, "trachuan", "missing-identity.jsonl"), filepath.Join(source, "trachuan", "previous-identity.jsonl")))
				return fakePredecessorVerifier(t, "20990101", nil, nil, nil, calls)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fixture(t)
			source, checkedWork, err := prepare()
			require.NoError(t, err)
			calls := 0
			verifier := tc.setup(t, source, checkedWork, &calls)
			base := filepath.Join(checkedWork, "20990102")
			require.NoError(t, os.MkdirAll(base, 0700))
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, verifyPredecessor: verifier}
			request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990102"}
			err = testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts)
			require.ErrorContains(t, err, tc.wantErr)
			require.Equal(t, tc.wantCalls, calls)
			require.NotContains(t, err.Error(), secretMarker)
			require.NoDirExists(t, filepath.Join(base, "snapshot"))
		})
	}
}

func TestExtractPredecessorDigests_RefusesMalformedShapes(t *testing.T) {
	validReportSHA := strings.Repeat("a", 64)
	validIdentitySHA := strings.Repeat("b", 64)
	baseResult := func() *releaseverify.Result {
		return &releaseverify.Result{
			Manifest:      fakePredecessorManifest("20990101", validReportSHA, validIdentitySHA),
			ManifestBytes: []byte(`{"ok":true}`),
			BundleBytes:   []byte(`{"ok":true}`),
		}
	}

	reportSHA, identitySHA, err := extractPredecessorDigests(baseResult(), "20990101")
	require.NoError(t, err)
	require.Equal(t, validReportSHA, reportSHA)
	require.Equal(t, validIdentitySHA, identitySHA)

	tests := []struct {
		name    string
		mutate  func(*releaseverify.Result) *releaseverify.Result
		wantErr string
	}{
		{"nil result", func(*releaseverify.Result) *releaseverify.Result { return nil }, "missing verified previous manifest"},
		{"nil manifest", func(r *releaseverify.Result) *releaseverify.Result { r.Manifest = nil; return r }, "missing verified previous manifest"},
		{"empty manifest bytes", func(r *releaseverify.Result) *releaseverify.Result { r.ManifestBytes = nil; return r }, "invalid verified previous manifest size"},
		{"oversized manifest bytes", func(r *releaseverify.Result) *releaseverify.Result {
			r.ManifestBytes = make([]byte, MaxPreviousManifestBytes+1)
			return r
		}, "invalid verified previous manifest size"},
		{"empty bundle bytes", func(r *releaseverify.Result) *releaseverify.Result { r.BundleBytes = nil; return r }, "invalid verified previous bundle size"},
		{"oversized bundle bytes", func(r *releaseverify.Result) *releaseverify.Result {
			r.BundleBytes = make([]byte, MaxPreviousSigstoreBytes+1)
			return r
		}, "invalid verified previous bundle size"},
		{"manifest rel differs", func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["rel"] = "20990103"; return r }, "verified previous manifest release mismatch"},
		{"manifest rel non-string", func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["rel"] = 20990101; return r }, "verified previous manifest release mismatch"},
		{"report missing", func(r *releaseverify.Result) *releaseverify.Result { delete(r.Manifest, "report"); return r }, "verified previous manifest missing report"},
		{"report wrong type", func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["report"] = "bad"; return r }, "verified previous manifest missing report"},
		{"report quality_pass false", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["report"].(map[string]any)["quality_pass"] = false
			return r
		}, "verified previous report did not pass"},
		{"report quality_pass non-bool", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["report"].(map[string]any)["quality_pass"] = "true"
			return r
		}, "verified previous report did not pass"},
		{"report sha256 wrong length", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["report"].(map[string]any)["sha256"] = "abcd"
			return r
		}, "verified previous manifest invalid report digest"},
		{"report sha256 uppercase", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["report"].(map[string]any)["sha256"] = strings.Repeat("A", 64)
			return r
		}, "verified previous manifest invalid report digest"},
		{"report sha256 non-string", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["report"].(map[string]any)["sha256"] = 123
			return r
		}, "verified previous manifest invalid report digest"},
		{"downstream missing", func(r *releaseverify.Result) *releaseverify.Result { delete(r.Manifest, "downstream"); return r }, "verified previous manifest missing downstream"},
		{"downstream wrong type string", func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["downstream"] = "bad"; return r }, "verified previous manifest missing downstream"},
		{"downstream wrong type slice", func(r *releaseverify.Result) *releaseverify.Result { r.Manifest["downstream"] = []any{}; return r }, "verified previous manifest missing downstream"},
		{"downstream version float64", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["downstream"].(map[string]any)["version"] = float64(1)
			return r
		}, "verified previous manifest invalid downstream version"},
		{"downstream version 2", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["downstream"].(map[string]any)["version"] = json.Number("2")
			return r
		}, "verified previous manifest invalid downstream version"},
		{"downstream version string", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["downstream"].(map[string]any)["version"] = "1"
			return r
		}, "verified previous manifest invalid downstream version"},
		{"downstream identity_sha256 wrong length", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["downstream"].(map[string]any)["identity_sha256"] = "abcd"
			return r
		}, "verified previous manifest invalid identity digest"},
		{"downstream identity_sha256 uppercase", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["downstream"].(map[string]any)["identity_sha256"] = strings.Repeat("B", 64)
			return r
		}, "verified previous manifest invalid identity digest"},
		{"downstream identity_sha256 non-string", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["downstream"].(map[string]any)["identity_sha256"] = 123
			return r
		}, "verified previous manifest invalid identity digest"},
		{"downstream changes_sha256 wrong length", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["downstream"].(map[string]any)["changes_sha256"] = "abcd"
			return r
		}, "verified previous manifest invalid changes digest"},
		{"downstream changes_sha256 uppercase", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["downstream"].(map[string]any)["changes_sha256"] = strings.Repeat("C", 64)
			return r
		}, "verified previous manifest invalid changes digest"},
		{"downstream changes_sha256 non-string", func(r *releaseverify.Result) *releaseverify.Result {
			r.Manifest["downstream"].(map[string]any)["changes_sha256"] = 123
			return r
		}, "verified previous manifest invalid changes digest"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := extractPredecessorDigests(tc.mutate(baseResult()), "20990101")
			require.ErrorContains(t, err, tc.wantErr)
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
			opts := RunOptions{ParserTable: parse.Default(), OCRCapture: &fakeCapture{}, recipePair: pair}
			request := DatabaseRequest{RunID: "invented", WorkDir: checkedWork, Rel: "20990102"}
			require.NoError(t, testRunStep(context.Background(), base, "snapshot", request, source, &bytes.Buffer{}, nil, nil, opts))
			frozen, err := os.ReadFile(filepath.Join(base, "snapshot", "trachuan", "previous-report.json"))
			require.NoError(t, err)
			require.Equal(t, previous, frozen)
		})
	}
}

func (p recipePair) name() string {
	return strings.Join([]string{string(rune('0' + p.snapshot)), string(rune('0' + p.parse))}, "-")
}
