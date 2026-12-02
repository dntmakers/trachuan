package releaseverify

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrameworksManifest_ClosedShape(t *testing.T) {
	for _, name := range []string{"valid", "wrong-kind", "unknown-field", "bad-digest", "missing-downstream", "wrong-version", "bad-recipe"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata/release-manifests/frameworks", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = parseManifest(data, Frameworks, "", "20990101")
			if (err == nil) != (name == "valid") {
				t.Fatalf("manifest acceptance: %v", err)
			}
			if _, err = parseManifest(data, Law, "vn", "20990101"); err == nil {
				t.Fatal("frameworks accepted as law")
			}
		})
	}
	if _, err := parseManifest(testManifest(t), Frameworks, "", "20990101_1"); err == nil {
		t.Fatal("law accepted as frameworks")
	}
}

func TestFrameworksVerify_BindsSignerAndRelease(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata/release-manifests/frameworks", "valid.json"))
	if err != nil {
		t.Fatal(err)
	}
	called := false
	runner := func(_ context.Context, _ string, args []string, _ []byte, _ []string) error {
		called = true
		want := `^https://github\.com/dntmakers/trachuan/\.github/workflows/frameworks-release\.yml@refs/heads/main$`
		if !strings.Contains(strings.Join(args, " "), want) {
			t.Fatal("wrong signer identity")
		}
		return nil
	}
	load := func() ([]byte, error) { return []byte("root"), nil }
	executable := func(string) (string, error) { return "/cosign", nil }
	if _, err = verifyBytes(context.Background(), Frameworks, "", "20990101", data, testBundle(t), load, t.TempDir(), executable, runner); err != nil || !called {
		t.Fatalf("verify failed: %v", err)
	}
	called = false
	if _, err = verifyBytes(context.Background(), Frameworks, "", "20990102", data, testBundle(t), load, t.TempDir(), executable, runner); err == nil || called {
		t.Fatal("accepted wrong release")
	}
}
