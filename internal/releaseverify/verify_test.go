package releaseverify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestVerify_BindsInputsAndFlags(t *testing.T) {
	data := testManifest(t)
	bundle := testBundle(t)
	root := []byte(`{"trustedRoot":true}`)
	path := filepath.Join(t.TempDir(), "root")
	if err := os.WriteFile(path, root, 0600); err != nil {
		t.Fatal(err)
	}
	called := false
	run := func(ctx context.Context, executable string, args []string, stdin []byte, env []string) error {
		called = true
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("runner has no deadline")
		}
		for _, value := range env {
			if strings.HasPrefix(value, "TUF_") || strings.HasPrefix(value, "SIGSTORE_") {
				t.Fatal("unsafe environment")
			}
		}
		if executable != "/verified/cosign" || !reflect.DeepEqual(stdin, data) {
			t.Fatal("incorrect executable or stdin")
		}
		expected := []string{"verify-blob", "--bundle", args[2], "--trusted-root", args[4], "--certificate-identity-regexp", `^https://github\.com/dntmakers/trachuan/\.github/workflows/corpus-release\.yml@refs/heads/main$`, "--certificate-oidc-issuer", "https://token.actions.githubusercontent.com", "--certificate-github-workflow-repository", "dntmakers/trachuan", "--certificate-github-workflow-ref", "refs/heads/main", "--certificate-github-workflow-sha", strings.Repeat("a", 40), "-"}
		if !reflect.DeepEqual(args, expected) {
			t.Fatalf("unexpected args %q", args)
		}
		for i, want := range map[int][]byte{2: bundle, 4: root} {
			got, err := os.ReadFile(args[i])
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("private copy %d mismatch", i)
			}
			info, err := os.Stat(args[i])
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("private copy mode %d", i)
			}
		}
		return nil
	}
	result, err := verify(context.Background(), Law, "vn", "20990101_1", data, bundle, path, func(string) (string, error) { return "/verified/cosign", nil }, run)
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("runner not called")
	}
	sum := sha256.Sum256(data)
	if result.SHA256 != hex.EncodeToString(sum[:]) || !reflect.DeepEqual(result.ManifestBytes, data) || !reflect.DeepEqual(result.BundleBytes, bundle) {
		t.Fatal("verified result differs from input")
	}
}
func TestVerify_RefusesRunnerFailure(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	if err := os.WriteFile(root, []byte("root"), 0600); err != nil {
		t.Fatal(err)
	}
	secret := "input-sensitive-marker"
	bundle := testBundle(t)
	called := false
	result, err := verify(context.Background(), Law, "vn", "20990101_1", testManifest(t), bundle, root, func(string) (string, error) { return "/verified/cosign", nil }, func(context.Context, string, []string, []byte, []string) error {
		called = true
		return errors.New(secret)
	})
	if err == nil || !called || strings.Contains(err.Error(), secret) || result != nil {
		t.Fatal("runner failure leaked input or returned result")
	}
}
