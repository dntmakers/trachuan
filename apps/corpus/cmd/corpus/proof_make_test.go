package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProof_MakeTestStopsWhenTempDirectoryFails(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "build.log")
	mktempLog := filepath.Join(dir, "mktemp.log")
	for name, source := range map[string]string{
		"mktemp": "#!/bin/sh\nprintf called > \"$PROOF_TEST_MKTEMP_LOG\"\nexit 1\n",
		"go":     "#!/bin/sh\nif [ \"$1\" = build ]; then printf 'build\\n' >> \"$PROOF_TEST_BUILD_LOG\"; fi\nexit 0\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0700); err != nil {
			t.Fatal(err)
		}
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("make", "test")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "PROOF_TEST_BUILD_LOG="+log, "PROOF_TEST_MKTEMP_LOG="+mktempLog)
	if err := cmd.Run(); err == nil {
		t.Error("make accepted failed temporary directory")
	}
	if data, err := os.ReadFile(mktempLog); err != nil || string(data) != "called" {
		t.Fatalf("mktemp was not invoked: %v", err)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("build ran after mktemp failure: %v", err)
	}
}
