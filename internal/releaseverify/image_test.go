package releaseverify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type imageFixtureDecision struct {
	Accept    bool   `json:"accept"`
	SHA256    string `json:"sha256"`
	Class     string `json:"class"`
	HostClass string `json:"host_class"`
}

func imageFixtures(t *testing.T) (string, map[string]imageFixtureDecision) {
	t.Helper()
	dir := filepath.Join("testdata", "image", "manifests")
	raw, err := os.ReadFile(filepath.Join(dir, "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]imageFixtureDecision
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	actual, want := map[string]bool{}, map[string]bool{}
	for _, entry := range entries {
		if entry.Name() != "expected.json" {
			actual[entry.Name()] = true
		}
	}
	for name := range expected {
		want[name] = true
	}
	if !reflect.DeepEqual(actual, want) {
		t.Fatal("fixture set differs from decisions")
	}
	return dir, expected
}

func TestImageManifest_SharedFixtures(t *testing.T) {
	dir, expected := imageFixtures(t)
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range expected {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			m, err := parseImageManifest(data, "", p)
			if want.Accept {
				sum := sha256.Sum256(data)
				if err != nil || hex.EncodeToString(sum[:]) != want.SHA256 {
					t.Fatalf("refused accepted fixture: %v", err)
				}
				if ref, _ := m["ref"].(string); m["release"] != strings.TrimPrefix(ref, "refs/tags/") {
					t.Fatal("wrong parsed release")
				}
				return
			}
			var refusal *imageManifestError
			if !errors.As(err, &refusal) || refusal.class != want.Class {
				t.Fatalf("got %v, want class %s", err, want.Class)
			}
		})
	}
}

func TestImageManifest_RequestedTag(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "image", "manifests", "valid-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tag   string
		class string
	}{{"", ""}, {"v0.1.1", ""}, {"v0.1.2", "requested"}, {"0.1.1", "requested"}, {"v0.1.1 ", "requested"}} {
		_, err = parseImageManifest(data, tc.tag, p)
		var refusal *imageManifestError
		if (tc.class == "") != (err == nil) || (err != nil && (!errors.As(err, &refusal) || refusal.class != tc.class)) {
			t.Fatalf("tag %q: %v", tc.tag, err)
		}
	}
}

func TestImageFlags_MatchHostPython(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	script := `import json,sys; sys.path.insert(0,sys.argv[1]); from deploy.host.updater.deploy_verify import policy,flags; p=policy(sys.argv[1]+"/deploy/host/deploy-policy.json"); print(json.dumps(flags(p,"release","dntmakers/trachuan","refs/tags/v0.1.1","` + strings.Repeat("a", 40) + `")))`
	out, err := exec.Command("python3", "-I", "-B", "-c", script, root).Output()
	if err != nil {
		t.Fatal(err)
	}
	var expected []string
	if err = json.Unmarshal(out, &expected); err != nil {
		t.Fatal(err)
	}
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		t.Fatal(err)
	}
	if got := imageFlags(p, "dntmakers/trachuan", "refs/tags/v0.1.1", strings.Repeat("a", 40)); !reflect.DeepEqual(got, expected) {
		t.Fatalf("flags mismatch: %q != %q", got, expected)
	}
}

func TestVerifyImage_BindsFlagsAndHostBundle(t *testing.T) {
	dir := filepath.Join("testdata", "image", "sigstore")
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	manifest, bundle, host := read("manifest.json"), read("valid.json"), read("host-bundle.tar.gz")
	root := []byte(`{"trustedRoot":true}`)
	calls := 0
	var fail error
	run := func(ctx context.Context, executable string, args []string, stdin []byte, env []string) error {
		calls++
		expected := []string{"verify-blob", "--bundle", args[2], "--trusted-root", args[4], "--certificate-identity-regexp", `^https://github\.com/dntmakers/trachuan/\.github/workflows/images\.yml@refs/tags/v[0-9]+\.[0-9]+\.[0-9]+$`, "--certificate-oidc-issuer", "https://token.actions.githubusercontent.com", "--certificate-github-workflow-repository", "dntmakers/trachuan", "--certificate-github-workflow-ref", "refs/tags/v0.1.1", "--certificate-github-workflow-sha", "0123456789abcdef0123456789abcdef01234567", "-"}
		if executable != "/verified/cosign" || !reflect.DeepEqual(args, expected) || !reflect.DeepEqual(stdin, manifest) {
			t.Fatalf("unexpected invocation %q", args)
		}
		return fail
	}
	verify := func(tag string, hostBundle []byte) (*ImageResult, error) {
		return verifyImageBytes(context.Background(), tag, manifest, bundle, hostBundle, func() ([]byte, error) { return root, nil }, t.TempDir(), func(string) (string, error) { return "/verified/cosign", nil }, run)
	}
	result, err := verify("v0.1.1", host)
	if err != nil || calls != 1 || !result.HasDescriptor || !bytes.Contains(result.Descriptor, []byte(BatchResponseV2)) || !bytes.Equal(result.HostBundle, host) || result.Release != "v0.1.1" || result.Commit != "0123456789abcdef0123456789abcdef01234567" {
		t.Fatalf("verified release %+v: %v", result, err)
	}
	for name, hostBundle := range map[string][]byte{"empty": nil, "oversize": make([]byte, 16*1024*1024+1)} {
		calls = 0
		if _, err = verify("v0.1.1", hostBundle); err == nil || calls != 0 {
			t.Fatalf("%s host bundle: %v after %d calls", name, err, calls)
		}
	}
	calls, fail = 0, errors.New("signature refused")
	if _, err = verify("v0.1.1", host); err == nil || calls != 1 {
		t.Fatalf("accepted refused signature: %v", err)
	}
	if _, err = Verify(context.Background(), Image, "", "v0.1.1", manifest, bundle); !errors.Is(err, ErrUnsupportedKind) {
		t.Fatalf("public manifest-only verification accepted an image release: %v", err)
	}
	if _, err = VerifyImage(context.Background(), "v0.1", manifest, bundle, host); err == nil {
		t.Fatal("accepted an invalid requested tag")
	}
}
