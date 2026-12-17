package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestProof_ProcessEntryProtection(t *testing.T) {
	cliPath, err := filepath.Abs(filepath.Join("..", "..", "internal", "cli", "cli.go"))
	if err != nil {
		t.Fatal(err)
	}
	mainPath, err := filepath.Abs("main.go")
	if err != nil {
		t.Fatal(err)
	}
	cliSource, err := os.ReadFile(cliPath)
	if err != nil {
		t.Fatal(err)
	}
	mainSource, err := os.ReadFile(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	injected := strings.Replace(string(cliSource), "\t\"io\"\n", "\t\"io\"\n\t\"os\"\n", 1)
	needle := "func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {"
	probe := needle + `
	_, _ = os.Stdout.Write([]byte("invented stdout\n"))
	_, _ = os.Stderr.Write([]byte("invented stderr\n"))
	if _, ok := ctx.Value(frameworksChildKey{}).(frameworksChild); ok {
		_ = os.WriteFile(os.Getenv("PROOF_TEST_CHILD_MARKER"), []byte("child"), 0600)
	}`
	if !strings.Contains(injected, needle) {
		t.Fatal("CLI entry not found")
	}
	injected = strings.Replace(injected, needle, probe, 1)
	for _, mutant := range []bool{false, true} {
		t.Run(map[bool]string{false: "protected", true: "unprotected"}[mutant], func(t *testing.T) {
			dir := t.TempDir()
			cliOverlay := filepath.Join(dir, "cli.go")
			if err := os.WriteFile(cliOverlay, []byte(injected), 0600); err != nil {
				t.Fatal(err)
			}
			replacements := map[string]string{cliPath: cliOverlay}
			if mutant {
				source := strings.Replace(string(mainSource), " || cli.IsFrameworksProof(os.Args[2:])", "", 1)
				if source == string(mainSource) {
					t.Fatal("process guard not found")
				}
				mainOverlay := filepath.Join(dir, "main.go")
				if err := os.WriteFile(mainOverlay, []byte(source), 0600); err != nil {
					t.Fatal(err)
				}
				replacements[mainPath] = mainOverlay
			}
			overlay, err := json.Marshal(struct{ Replace map[string]string }{replacements})
			if err != nil {
				t.Fatal(err)
			}
			overlayPath := filepath.Join(dir, "overlay.json")
			if err = os.WriteFile(overlayPath, overlay, 0600); err != nil {
				t.Fatal(err)
			}
			binary := filepath.Join(dir, "corpus")
			build := exec.Command("go", "build", "-tags", "frameworksproof", "-overlay", overlayPath, "-o", binary, ".")
			if data, buildErr := build.CombinedOutput(); buildErr != nil {
				t.Fatalf("build: %v: %s", buildErr, data)
			}
			marker := filepath.Join(dir, "marker")
			cmd := exec.Command(binary, "frameworks", "proof", "unknown")
			cmd.Env = append(os.Environ(), "FRAMEWORKS_WORK_DIR=", "GODEBUG=", "PROOF_TEST_CHILD_MARKER="+marker)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err = cmd.Run()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 2 {
				t.Fatalf("exit: %v", err)
			}
			if mutant {
				if stdout.String() != "invented stdout\n" || stderr.String() != "invented stderr\n" {
					t.Errorf("unprotected control: %q %q", stdout.String(), stderr.String())
				}
			} else if stdout.Len() != 0 || stderr.Len() != 0 {
				t.Errorf("streams leaked: %q %q", stdout.String(), stderr.String())
			}
			data, err := os.ReadFile(marker)
			if err != nil || string(data) != "child" {
				t.Fatalf("isolated child marker: %q %v", data, err)
			}
		})
	}
}
