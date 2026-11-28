package releaseverify

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func testBundle(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "deploy", "testdata", "release-manifests", "law", "sigstore", "valid.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func testCosignPath(t *testing.T) string {
	t.Helper()
	if path := os.Getenv("CORPUS_COSIGN"); path != "" {
		return path
	}
	home, err := accountHome()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(home, ".local", "opt", "cosign", "v3.1.4", "cosign")
}

func verify(ctx context.Context, kind Kind, country, rel string, manifest, bundle []byte, rootPath string, executable func(string) (string, error), runner commandRunner) (*Result, error) {
	return verifyBytes(ctx, kind, country, rel, manifest, bundle, func() ([]byte, error) { return os.ReadFile(rootPath) }, filepath.Dir(rootPath), executable, runner)
}
