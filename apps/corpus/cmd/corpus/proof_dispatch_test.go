package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProof_RejectsMalformedDispatch(t *testing.T) {
	for _, tags := range []string{"", "frameworksproof"} {
		t.Run(tags, func(t *testing.T) {
			binary := filepath.Join(t.TempDir(), "corpus")
			args := []string{"build", "-o", binary}
			if tags != "" {
				args = append(args, "-tags", tags)
			}
			args = append(args, ".")
			if data, err := exec.Command("go", args...).CombinedOutput(); err != nil {
				t.Fatalf("build: %v: %s", err, data)
			}
			for _, call := range [][]string{{"proof"}, {"proof", "unknown"}, {"proof", "freeze"}, {"proof", "run", "extra", "argument"}, {"--help", "proof"}, {"--", "proof"}, {"--input", "proof"}, {"proof", "--help"}, {"proof", "--"}, {"proof", ""}} {
				assertProofExit(t, binary, call, 2)
			}
			want := 2
			if tags != "" {
				want = 1
			}
			assertProofExit(t, binary, []string{"proof", "run", "0123456789abcdef0123456789abcdef"}, want)
			if tags != "" && runtime.GOOS == "darwin" {
				root, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Chmod(root, 0700); err != nil {
					t.Fatal(err)
				}
				target := filepath.Join(root, "target")
				if err = os.Mkdir(target, 0700); err != nil {
					t.Fatal(err)
				}
				link := filepath.Join(root, "link")
				if err = os.Symlink(target, link); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(binary, "frameworks", "proof", "unknown")
				cmd.Env = append(os.Environ(), "FRAMEWORKS_WORK_DIR="+link)
				var out, errout bytes.Buffer
				cmd.Stdout, cmd.Stderr = &out, &errout
				err = cmd.Run()
				exit, ok := err.(*exec.ExitError)
				if !ok || exit.ExitCode() != 2 || out.Len() != 0 || errout.Len() != 0 {
					t.Fatalf("linked root: %v, stdout %q, stderr %q", err, out.String(), errout.String())
				}
				if _, statErr := os.Stat(filepath.Join(target, "diagnostics")); !os.IsNotExist(statErr) {
					t.Fatalf("linked root was used: %v", statErr)
				}
				cmd = exec.Command(binary, "frameworks", "proof", "unknown")
				cmd.Env = append(os.Environ(), "FRAMEWORKS_WORK_DIR="+target)
				err = cmd.Run()
				exit, ok = err.(*exec.ExitError)
				if !ok || exit.ExitCode() != 2 {
					t.Fatalf("checked root: %v", err)
				}
				entries, err := os.ReadDir(filepath.Join(target, "diagnostics"))
				if err != nil || len(entries) != 1 {
					t.Fatalf("diagnostics: %v, %d entries", err, len(entries))
				}
				data, err := os.ReadFile(filepath.Join(target, "diagnostics", entries[0].Name()))
				if err != nil || string(data) != "unknown usage\n" {
					t.Fatalf("diagnostics: %q, %v", data, err)
				}
			}
			for _, tc := range []struct {
				args    []string
				status  int
				message string
			}{
				{[]string{"--help", "extra"}, 2, "usage: corpus frameworks build"},
				{[]string{"import-titles", "--input", "proof"}, 1, "frameworks titles command failed"},
				{[]string{"invented", "proof"}, 1, "frameworks command failed"},
				{[]string{"", "proof"}, 2, "usage: corpus frameworks build"},
				{[]string{"build", "proof"}, 2, "usage: corpus frameworks build"},
			} {
				ordinary := exec.Command(binary, append([]string{"frameworks"}, tc.args...)...)
				ordinary.Env = append(os.Environ(), "FRAMEWORKS_WORK_DIR=", "FRAMEWORKS_SOURCE_DIR=/invalid")
				var ordinaryOut, ordinaryErr bytes.Buffer
				ordinary.Stdout, ordinary.Stderr = &ordinaryOut, &ordinaryErr
				err := ordinary.Run()
				exit, ok := err.(*exec.ExitError)
				if !ok || exit.ExitCode() != tc.status || ordinaryOut.Len() != 0 || !strings.Contains(ordinaryErr.String(), tc.message) {
					t.Errorf("ordinary call %q: error %v, stdout %q, stderr %q", tc.args, err, ordinaryOut.String(), ordinaryErr.String())
				}
			}
		})
	}
}

func assertProofExit(t *testing.T, binary string, call []string, want int) {
	t.Helper()
	cmd := exec.Command(binary, append([]string{"frameworks"}, call...)...)
	cmd.Env = append(os.Environ(), "FRAMEWORKS_WORK_DIR=", "FRAMEWORKS_SOURCE_DIR=/invalid")
	var out, errout bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errout
	err := cmd.Run()
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() != want || out.Len() != 0 || errout.Len() != 0 {
		t.Errorf("call %q: error %v, stdout %q, stderr %q", call, err, out.String(), errout.String())
	}
}
