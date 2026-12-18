package command

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
)

func testConfig(t *testing.T) build.Config {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return build.Config{RegistryPath: filepath.Join(wd, "sources", "frameworks.yaml"), SourceDir: os.Getenv("FRAMEWORKS_SOURCE_DIR")}
}

func TestRun_UsesDispatcherConfigNotCwdOrEnv(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sources"), 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"catalog":{"groups":[{"id":"private-citation","title":"invented-private-title","controls":[]}]}}`)
	sum := sha256.Sum256(data)
	if err := os.WriteFile(filepath.Join(dir, "fixture.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	registry := fmt.Sprintf("frameworks:\n  - code: alpha\n    version: '1.0'\n    name: Invented\n    publisher: Invented\n    language: en\n    access: licensed\n    ordinal: 1\n    citation_scheme: invented\n    parser: nist-oscal-800-53\n    expected_controls: 1\n    files:\n      - path: fixture.json\n        sha256: %x\n        size: %d\n        role: catalog\n        format: oscal-json\n", sum, len(data))
	if err := os.WriteFile(filepath.Join(dir, "sources", "frameworks.yaml"), []byte(registry), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("FRAMEWORKS_SOURCE_DIR", t.TempDir())
	cfg := build.Config{RegistryPath: filepath.Join(dir, "sources", "frameworks.yaml"), SourceDir: dir}
	var out bytes.Buffer
	if err := RunWithOptions(t.Context(), cfg, []string{"alpha", "1.0"}, &out, build.NewLazyPDFRuntime(t.Context()), parse.Default()); err != nil {
		t.Fatal(err)
	}
	if out.String() != "controls: 1\n" {
		t.Fatalf("unexpected output %q", out.String())
	}
	if err := RunWithOptions(t.Context(), build.Config{}, []string{"alpha", "1.0"}, &out, build.NewLazyPDFRuntime(t.Context()), parse.Default()); err == nil {
		t.Fatal("empty config accepted")
	}
}
