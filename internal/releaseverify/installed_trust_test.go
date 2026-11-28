package releaseverify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/testwait"
)

func TestInstalledTrust_AlteredCheckout(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("installed Cosign proof requires macOS")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	sandbox := t.TempDir()
	checkout := filepath.Join(sandbox, "checkout")
	if err = os.MkdirAll(filepath.Join(checkout, "deploy", "host"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(checkout, "deploy", "sigstore"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(checkout, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	original := string(embeddedPolicy)
	forged := strings.Replace(original, `corpus-release\\.yml`, `wrong\\.yml`, 1)
	if forged == original {
		t.Fatal("policy identity not replaced")
	}
	forgedPolicy, policyErr := parsePolicy([]byte(forged))
	if policyErr != nil {
		t.Fatalf("altered policy is invalid: %v", policyErr)
	}
	if !regexp.MustCompile(forgedPolicy.corpusIdentity["dntmakers/trachuan"]).MatchString("https://github.com/dntmakers/trachuan/.github/workflows/wrong.yml@refs/heads/main") {
		t.Fatal("altered policy does not admit the alternate signer")
	}
	for path, data := range map[string][]byte{"deploy/host/deploy-policy.json": []byte(forged), "deploy/sigstore/cosign-checksums.json": []byte(`{"version":"v3.1.4","checksums":{"darwin-arm64":"` + strings.Repeat("0", 64) + `","darwin-amd64":"` + strings.Repeat("0", 64) + `"}}`)} {
		if err = os.WriteFile(filepath.Join(checkout, path), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	fixtures := filepath.Join(repo, "deploy", "testdata", "release-manifests", "law")
	for source, dest := range map[string]string{filepath.Join(fixtures, "valid-schema-7.json"): "manifest.json", filepath.Join(fixtures, "sigstore", "wrong-workflow.json"): "wrong-workflow.json", filepath.Join(fixtures, "sigstore", "trusted_root.json"): "root.json"} {
		data, readErr := os.ReadFile(source)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err = os.WriteFile(filepath.Join(checkout, dest), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	defer cancel()
	binary := filepath.Join(sandbox, "verifier-test")
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", binary, "./internal/releaseverify")
	build.Dir = repo
	build.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off")
	if output, buildErr := build.CombinedOutput(); buildErr != nil {
		t.Fatalf("build installed verifier: %v: %s", buildErr, output)
	}
	env := []string{}
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "HOME=") && !strings.HasPrefix(item, "TMPDIR=") && !strings.HasPrefix(item, "CORPUS_COSIGN=") {
			env = append(env, item)
		}
	}
	env = append(env, "RELEASEVERIFY_INSTALLED_PROBE=1", "HOME="+checkout, "TMPDIR="+checkout, "CORPUS_COSIGN="+testCosignPath(t))
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestInstalledTrust_Probe$")
	cmd.Dir = checkout
	cmd.Env = env
	if output, runErr := cmd.CombinedOutput(); runErr != nil {
		t.Fatalf("installed verifier: %v: %s", runErr, output)
	}
}
func TestInstalledTrust_Probe(t *testing.T) {
	if os.Getenv("RELEASEVERIFY_INSTALLED_PROBE") != "1" {
		t.Skip("installed-binary probe only")
	}
	rules, err := parsePolicy(embeddedPolicy)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rules.corpusIdentity["dntmakers/trachuan"], "wrong") {
		t.Fatal("accepted checkout policy")
	}
	manifest, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := os.ReadFile("wrong-workflow.json")
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.ReadFile("root.json")
	if err != nil {
		t.Fatal(err)
	}
	called := false
	_, err = verifyBytes(context.Background(), Law, "vn", "20990102_1", manifest, bundle, func() ([]byte, error) { return root, nil }, t.TempDir(), func(dir string) (string, error) {
		dest := filepath.Join(dir, "cosign")
		return dest, stageCosign(os.Getenv("CORPUS_COSIGN"), dest)
	}, func(ctx context.Context, path string, args []string, input []byte, env []string) error {
		called = true
		return runCommand(ctx, path, args, input, env)
	})
	if err == nil || !called {
		t.Fatal("installed verifier did not reject alternate signer with its embedded pin")
	}
}
