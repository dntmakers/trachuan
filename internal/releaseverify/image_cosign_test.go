package releaseverify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"danny.vn/trachuan/internal/testwait"
)

const offlineSandbox = "(version 1)(allow default)(deny network*)"

type hostDecision struct {
	Accepted   bool   `json:"accepted"`
	SHA256     string `json:"sha256"`
	Descriptor bool   `json:"descriptor"`
	Calls      int    `json:"calls"`
}

func sandboxRunner(called *int) commandRunner {
	return func(ctx context.Context, path string, args []string, stdin []byte, env []string) error {
		*called++
		cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append([]string{"-p", offlineSandbox, path}, args...)...)
		cmd.Env = env
		cmd.Stdin = bytes.NewReader(stdin)
		return cmd.Run()
	}
}

func TestImageSigstore_RealCosignOffline(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("MacBook Cosign pin and sandbox required")
	}
	cosign := testCosignPath(t)
	if _, err := os.Stat(cosign); err != nil {
		t.Fatalf("pinned Cosign unavailable: %v", err)
	}
	ctx := testwait.Context(t, context.Background())
	netcheck := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", "-p", offlineSandbox, "/usr/bin/python3", "-I", "-c", `import errno,socket
s=socket.socket()
try: s.connect(('127.0.0.1',1))
except OSError as e: assert e.errno == errno.EPERM
else: raise RuntimeError('network allowed')`)
	if output, err := netcheck.CombinedOutput(); err != nil {
		t.Fatalf("network sandbox did not deny connections: %v: %s", err, output)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := filepath.Join("testdata", "image", "sigstore")
	read := func(name string) []byte {
		data, readErr := os.ReadFile(filepath.Join(fixtures, name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		return data
	}
	manifest, host, trustPath := read("manifest.json"), read("host-bundle.tar.gz"), filepath.Join(fixtures, "trusted_root.json")
	flipped := bytes.Clone(host)
	flipped[len(flipped)-1] ^= 1
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		t.Fatal(err)
	}
	workflow := `^https://github\.com/dntmakers/trachuan/\.github/workflows/`
	cases := []struct {
		name, bundle, tag string
		manifest, host    []byte
		accept, invoke    bool
		hostParity        bool
		control           map[string]string
	}{
		{"valid", "valid.json", "v0.1.1", manifest, host, true, true, true, nil},
		{"valid without requested tag", "valid.json", "", manifest, host, true, true, false, nil},
		{"requested tag differs", "valid.json", "v0.1.2", manifest, host, false, false, false, nil},
		{"tampered manifest", "valid.json", "v0.1.1", read("tampered-manifest.json"), host, false, true, false, nil},
		{"host bundle hash mismatch", "valid.json", "v0.1.1", manifest, flipped, false, true, true, nil},
		{"rollback workflow", "rollback.json", "v0.1.1", manifest, host, false, true, true, map[string]string{"--certificate-identity-regexp": workflow + `rollback\.yml@refs/heads/main$`, "--certificate-github-workflow-ref": "refs/heads/main"}},
		{"rollback workflow at tag", "rollback-tag.json", "v0.1.1", manifest, host, false, true, true, map[string]string{"--certificate-identity-regexp": workflow + `rollback\.yml@refs/tags/v0\.1\.1$`}},
		{"dispatch from main", "branch.json", "v0.1.1", manifest, host, false, true, true, map[string]string{"--certificate-identity-regexp": workflow + `images\.yml@refs/heads/main$`, "--certificate-github-workflow-ref": "refs/heads/main"}},
		{"wrong ref", "wrong-ref.json", "v0.1.1", manifest, host, false, true, true, map[string]string{"--certificate-github-workflow-ref": "refs/tags/v0.1.2"}},
		{"wrong commit", "wrong-sha.json", "v0.1.1", manifest, host, false, true, true, map[string]string{"--certificate-github-workflow-sha": "cccccccccccccccccccccccccccccccccccccccc"}},
		{"wrong repository", "wrong-repository.json", "v0.1.1", manifest, host, false, true, true, map[string]string{"--certificate-github-workflow-repository": "unknown/repo"}},
		{"wrong issuer", "wrong-issuer.json", "v0.1.1", manifest, host, false, true, true, map[string]string{"--certificate-oidc-issuer": "https://issuer.invalid"}},
		{"corpus signer", "corpus.json", "v0.1.1", manifest, host, false, true, true, map[string]string{"--certificate-identity-regexp": p.corpusIdentity["dntmakers/trachuan"], "--certificate-github-workflow-ref": "refs/heads/main"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bundle := read(tc.bundle)
			stage := func(dir string) (string, error) {
				dest := filepath.Join(dir, "cosign")
				return dest, stageCosign(cosign, dest)
			}
			if tc.control != nil {
				tmp := t.TempDir()
				bundlePath := filepath.Join(tmp, "bundle.json")
				if err = os.WriteFile(bundlePath, bundle, 0600); err != nil {
					t.Fatal(err)
				}
				flags := imageFlags(p, "dntmakers/trachuan", "refs/tags/v0.1.1", "0123456789abcdef0123456789abcdef01234567")
				for i := 0; i+1 < len(flags); i += 2 {
					if value, ok := tc.control[flags[i]]; ok {
						flags[i+1] = value
					}
				}
				path, stageErr := stage(tmp)
				if stageErr != nil {
					t.Fatal(stageErr)
				}
				args := append([]string{"verify-blob", "--bundle", bundlePath, "--trusted-root", trustPath}, append(flags, "-")...)
				controls := 0
				if err = sandboxRunner(&controls)(ctx, path, args, tc.manifest, []string{"HOME=" + tmp, "TMPDIR=" + tmp, "PATH=/usr/bin:/bin"}); err != nil {
					t.Fatalf("bundle does not verify under its own claims: %v", err)
				}
			}
			calls := 0
			result, verifyErr := verifyImageBytes(ctx, tc.tag, tc.manifest, bundle, tc.host, func() ([]byte, error) { return os.ReadFile(trustPath) }, t.TempDir(), stage, sandboxRunner(&calls))
			if (verifyErr == nil) != tc.accept || (calls == 1) != tc.invoke || calls > 1 {
				t.Fatalf("Go decision %v, Cosign calls %d", verifyErr, calls)
			}
			sum := sha256.Sum256(tc.manifest)
			if tc.accept {
				authorization, authErr := authorizeWorkshop(result)
				if result.SHA256 != hex.EncodeToString(sum[:]) || !result.HasDescriptor || authErr != nil || authorization.Baseline != 101 || authorization.Sequence != 120 || authorization.Commit != "0123456789abcdef0123456789abcdef01234567" || authorization.Release != "v0.1.1" {
					t.Fatalf("wrong verified release: %v", authErr)
				}
			}
			if !tc.hostParity {
				return
			}
			release := t.TempDir()
			for name, data := range map[string][]byte{"manifest.json": tc.manifest, "manifest.sigstore.json": bundle, "host-bundle.tar.gz": tc.host} {
				if err = os.WriteFile(filepath.Join(release, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			harness := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-B", filepath.Join(root, "internal/releaseverify/testdata/image/host_harness.py"), root, release, filepath.Join(root, "internal/releaseverify", trustPath), cosign)
			harness.Env = []string{"HOME=" + release, "TMPDIR=" + release, "PATH=/usr/bin:/bin"}
			out, runErr := harness.Output()
			if runErr != nil {
				t.Fatalf("host harness failed: %v", runErr)
			}
			var got hostDecision
			if err = json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			want := hostDecision{Accepted: tc.accept, Calls: 1}
			if tc.accept {
				want.SHA256, want.Descriptor = hex.EncodeToString(sum[:]), true
			}
			if got != want {
				t.Fatalf("host decision %+v, want %+v", got, want)
			}
		})
	}
}

func TestImageSigstore_WorkshopAuthorizationUsesManagedRoot(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("MacBook Cosign pin and sandbox required")
	}
	cosign := testCosignPath(t)
	if _, err := os.Stat(cosign); err != nil {
		t.Fatalf("pinned Cosign unavailable: %v", err)
	}
	ctx := testwait.Context(t, context.Background())
	fixtures := filepath.Join("testdata", "image", "sigstore")
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(fixtures, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	manifest, host := read("manifest.json"), read("host-bundle.tar.gz")
	stage := func(dir string) (string, error) {
		dest := filepath.Join(dir, "cosign")
		return dest, stageCosign(cosign, dest)
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	if _, err = verifyWorkshopManaged(ctx, home, manifest, read("valid.json"), host, stage, sandboxRunner(&calls)); authorizationCode(err) != AuthorizationUnverified || calls != 0 {
		t.Fatalf("missing managed root: %v after %d calls", err, calls)
	}
	m, err := openManaged(home, true)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(filepath.Join(m.path, "trusted_root.json"), read("trusted_root.json"), 0600)
	m.Close()
	if err != nil {
		t.Fatal(err)
	}
	got, err := verifyWorkshopManaged(ctx, home, manifest, read("valid.json"), host, stage, sandboxRunner(&calls))
	sum := sha256.Sum256(manifest)
	if err != nil || got.Baseline != 101 || got.Sequence != 120 || got.ManifestSHA256 != hex.EncodeToString(sum[:]) || !bytes.Equal(got.ManifestBytes, manifest) || !bytes.Equal(got.HostBundle, host) {
		t.Fatalf("authorization %+v: %v", got, err)
	}
	if _, err = verifyWorkshopManaged(ctx, home, manifest, read("rollback.json"), host, stage, sandboxRunner(&calls)); authorizationCode(err) != AuthorizationUnverified {
		t.Fatalf("rollback signer: %v", err)
	}
}
