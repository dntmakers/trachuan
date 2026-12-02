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

type syntheticDecision struct {
	Accepted bool   `json:"accepted"`
	SHA256   string `json:"sha256"`
}
type syntheticResults struct {
	Host    syntheticDecision `json:"host"`
	Signing syntheticDecision `json:"signing"`
	Calls   map[string]int    `json:"calls"`
}

func TestSyntheticSigstore_ThreeVerifierPathsOffline(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("MacBook Cosign pin and sandbox required")
	}
	cosign := testCosignPath(t)
	if _, err := os.Stat(cosign); err != nil {
		t.Fatalf("pinned Cosign unavailable: %v", err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(root, "deploy/testdata/release-manifests/law")
	proof := filepath.Join(fixture, "sigstore")
	if generated := os.Getenv("SIGSTORE_FIXTURES_DIR"); generated != "" {
		proof = generated
	}
	netCtx, netCancel := context.WithCancel(testwait.Context(t, context.Background()))
	defer netCancel()
	netcheck := exec.CommandContext(netCtx, "/usr/bin/sandbox-exec", "-p", "(version 1)(allow default)(deny network*)", "/usr/bin/python3", "-I", "-c", `import errno,socket
s=socket.socket()
try: s.connect(('127.0.0.1',1))
except OSError as e: assert e.errno == errno.EPERM
else: raise RuntimeError('network allowed')`)
	if output, checkErr := netcheck.CombinedOutput(); checkErr != nil {
		t.Fatalf("network sandbox did not deny connections: %v: %s", checkErr, output)
	}
	manifest, err := os.ReadFile(filepath.Join(fixture, "valid-schema-7.json"))
	if err != nil {
		t.Fatal(err)
	}
	trust, err := os.ReadFile(filepath.Join(proof, "trusted_root.json"))
	if err != nil {
		t.Fatal(err)
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := openManaged(home, true)
	if err != nil {
		t.Fatal(err)
	}
	trustPath := filepath.Join(m.path, "trusted_root.json")
	if err = os.WriteFile(trustPath, trust, 0600); err != nil {
		m.Close()
		t.Fatal(err)
	}
	m.Close()
	tampered, err := os.ReadFile(filepath.Join(proof, "tampered-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	alternates := map[string][2]string{
		"legacy":            {"", ""},
		"missing-proof":     {"", ""},
		"wrong-issuer":      {"--certificate-oidc-issuer", "https://issuer.invalid"},
		"wrong-workflow":    {"--certificate-identity-regexp", `^https://github\.com/dntmakers/trachuan/\.github/workflows/wrong\.yml@refs/heads/main$`},
		"wrong-repository":  {"--certificate-github-workflow-repository", "unknown/repo"},
		"wrong-ref":         {"--certificate-github-workflow-ref", "refs/heads/other"},
		"wrong-commit":      {"--certificate-github-workflow-sha", "cccccccccccccccccccccccccccccccccccccccc"},
		"frameworks-signer": {"--certificate-identity-regexp", `^https://github\.com/dntmakers/trachuan/\.github/workflows/frameworks-release\.yml@refs/heads/main$`},
	}
	cases := []struct {
		name, bundle   string
		manifest       []byte
		accept, invoke bool
	}{
		{"valid", "valid.json", manifest, true, true},
		{"proof-only", "proof-only.json", manifest, true, true},
		{"tampered", "valid.json", tampered, false, true},
		{"missing-proof", "missing-proof.json", manifest, false, true},
		{"wrong-issuer", "wrong-issuer.json", manifest, false, true},
		{"wrong-workflow", "wrong-workflow.json", manifest, false, true},
		{"wrong-repository", "wrong-repository.json", manifest, false, true},
		{"wrong-ref", "wrong-ref.json", manifest, false, true},
		{"wrong-commit", "wrong-sha.json", manifest, false, true},
		{"frameworks-signer", "frameworks.json", manifest, false, true},
		{"legacy", "legacy.json", manifest, false, false},
		{"spoofed-legacy", "spoofed-legacy.json", manifest, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bundle, readErr := os.ReadFile(filepath.Join(proof, tc.bundle))
			if readErr != nil {
				t.Fatal(readErr)
			}
			tmp := t.TempDir()
			manifestPath, bundlePath := filepath.Join(tmp, "manifest.json"), filepath.Join(tmp, "bundle.json")
			if err = os.WriteFile(manifestPath, tc.manifest, 0600); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(bundlePath, bundle, 0600); err != nil {
				t.Fatal(err)
			}
			if alternate, ok := alternates[tc.name]; ok {
				p, policyErr := parsePolicy(embeddedPolicy)
				if policyErr != nil {
					t.Fatal(policyErr)
				}
				dest := filepath.Join(tmp, "cosign")
				if stageErr := stageCosign(cosign, dest); stageErr != nil {
					t.Fatal(stageErr)
				}
				args := []string{"-p", "(version 1)(allow default)(deny network*)", dest, "verify-blob", "--bundle", bundlePath, "--trusted-root", trustPath}
				flags := certificateFlags(p, "dntmakers/trachuan", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
				if alternate[0] != "" {
					found := false
					for i := 0; i+1 < len(flags); i += 2 {
						if flags[i] == alternate[0] {
							flags[i+1] = alternate[1]
							found = true
						}
					}
					if !found {
						t.Fatal("alternate claim flag missing")
					}
				}
				args = append(args, flags...)
				args = append(args, manifestPath)
				altCtx, altCancel := context.WithCancel(testwait.Context(t, context.Background()))
				defer altCancel()
				cmd := exec.CommandContext(altCtx, "/usr/bin/sandbox-exec", args...)
				cmd.Env = []string{"HOME=" + tmp, "TMPDIR=" + tmp, "PATH=/usr/bin:/bin"}
				output, controlErr := cmd.CombinedOutput()
				if (controlErr == nil) != (tc.name != "missing-proof") {
					t.Fatalf("unexpected Cosign control decision: %v: %s", controlErr, output)
				}
			}
			called := false
			runner := func(ctx context.Context, path string, args []string, stdin []byte, env []string) error {
				called = true
				all := append([]string{"-p", "(version 1)(allow default)(deny network*)", path}, args...)
				cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", all...)
				cmd.Env = env
				cmd.Stdin = bytes.NewReader(stdin)
				return cmd.Run()
			}
			result, verifyErr := verifyManaged(context.Background(), home, Law, "vn", "20990102_1", tc.manifest, bundle, func(dir string) (string, error) {
				dest := filepath.Join(dir, "cosign")
				return dest, stageCosign(cosign, dest)
			}, runner)
			if (verifyErr == nil) != tc.accept || called != tc.invoke {
				t.Fatalf("Go decision=%v invoked=%v", verifyErr, called)
			}
			sum := sha256.Sum256(tc.manifest)
			digest := hex.EncodeToString(sum[:])
			if tc.accept && (result == nil || result.SHA256 != digest) {
				t.Fatal("Go manifest hash mismatch")
			}
			if !tc.accept && result != nil {
				t.Fatal("Go returned an unverified result")
			}
			ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
			defer cancel()
			command := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-B", filepath.Join(root, "internal/releaseverify/testdata/sigstore_harness.py"), root, manifestPath, bundlePath, trustPath, cosign)
			command.Env = []string{"HOME=" + tmp, "TMPDIR=" + tmp, "PATH=/usr/bin:/bin"}
			out, runErr := command.CombinedOutput()
			if runErr != nil {
				t.Fatalf("Python harness failed: %v: %s", runErr, out)
			}
			var got syntheticResults
			if err = json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			want := syntheticDecision{Accepted: tc.accept}
			if tc.accept {
				want.SHA256 = digest
			}
			calls := 0
			if tc.invoke {
				calls = 1
			}
			if got.Host != want || got.Signing != want || got.Calls["host"] != calls || got.Calls["signing"] != calls {
				t.Fatalf("Python decisions %+v, expected %+v and %d calls", got, want, calls)
			}
		})
	}
}

func TestSyntheticSigstore_FrameworksRejectsLawSigner(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("MacBook Cosign pin and sandbox required")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	proof := filepath.Join(root, "internal/releaseverify/testdata/release-manifests/frameworks/sigstore")
	manifest, err := os.ReadFile(filepath.Join(root, "internal/releaseverify/testdata/release-manifests/frameworks/valid.json"))
	if err != nil {
		t.Fatal(err)
	}
	trust, err := os.ReadFile(filepath.Join(proof, "trusted_root.json"))
	if err != nil {
		t.Fatal(err)
	}
	called := false
	allowLaw := false
	runner := func(ctx context.Context, path string, args []string, stdin []byte, env []string) error {
		called = true
		if allowLaw {
			p, policyErr := parsePolicy(embeddedPolicy)
			if policyErr != nil {
				t.Fatal(policyErr)
			}
			for i := range args {
				if args[i] == "--certificate-identity-regexp" {
					args[i+1] = p.corpusIdentity["dntmakers/trachuan"]
				}
			}
		}
		cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append([]string{"-p", "(version 1)(allow default)(deny network*)", path}, args...)...)
		cmd.Env = env
		cmd.Stdin = bytes.NewReader(stdin)
		output, runErr := cmd.CombinedOutput()
		if runErr != nil {
			t.Logf("cosign: %s", output)
		}
		return runErr
	}
	for _, tc := range []struct {
		name   string
		accept bool
	}{{"frameworks", true}, {"valid", false}} {
		bundle, readErr := os.ReadFile(filepath.Join(proof, tc.name+".json"))
		if readErr != nil {
			t.Fatal(readErr)
		}
		called = false
		_, err = verifyBytes(context.Background(), Frameworks, "", "20990101", manifest, bundle, func() ([]byte, error) { return trust, nil }, t.TempDir(), func(dir string) (string, error) {
			dest := filepath.Join(dir, "cosign")
			return dest, stageCosign(testCosignPath(t), dest)
		}, runner)
		if (err == nil) != tc.accept || !called {
			t.Fatalf("signer %s: %v", tc.name, err)
		}
		if tc.name == "valid" {
			allowLaw = true
			_, err = verifyBytes(context.Background(), Frameworks, "", "20990101", manifest, bundle, func() ([]byte, error) { return trust, nil }, t.TempDir(), func(dir string) (string, error) {
				dest := filepath.Join(dir, "cosign")
				return dest, stageCosign(testCosignPath(t), dest)
			}, runner)
			if err != nil {
				t.Fatalf("law signer control: %v", err)
			}
		}
	}
}
