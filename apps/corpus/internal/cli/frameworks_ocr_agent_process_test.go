package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAgentImport_ProcessOutput(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "corpus")
	build := exec.Command("go", "build", "-o", binary, "../../cmd/corpus")
	build.Env = append(os.Environ(), "GOPROXY=off")
	output, err := build.CombinedOutput()
	require.NoError(t, err, "%s", output)

	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"bad arguments", []string{"agent-import"}, 2},
		{"missing configuration", []string{"agent-import", "code", "version", "--run-id", "0123456789abcdef0123456789abcdef"}, 1},
		{"export bad arguments", []string{"agent-export"}, 2},
		{"corrected export bad arguments", []string{"agent-export", "code", "version", "--handoff"}, 2},
		{"corrected export wrong option", []string{"agent-export", "code", "version", "--run-id", "0123456789abcdef0123456789abcdef"}, 2},
		{"corrected export missing configuration", []string{"agent-export", "code", "version", "--handoff", "0123456789abcdef0123456789abcdef"}, 1},
		{"correction bad arguments", []string{"correction-import"}, 2},
		{"correction missing configuration", []string{"correction-import", "code", "version", "--run-id", "0123456789abcdef0123456789abcdef"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"frameworks", "ocr"}, tc.args...)
			cmd := exec.Command(binary, args...)
			fixture := t.TempDir()
			cmd.Dir = fixture
			for _, entry := range os.Environ() {
				if !strings.HasPrefix(entry, "FRAMEWORKS_") && !strings.HasPrefix(entry, "TRACHUAN_FRAMEWORKS_INTERNAL_CHILD_") && !strings.HasPrefix(entry, "HOME=") && !strings.HasPrefix(entry, "TMPDIR=") && !strings.HasPrefix(entry, "XDG_") {
					cmd.Env = append(cmd.Env, entry)
				}
			}
			cmd.Env = append(cmd.Env, "HOME="+fixture, "TMPDIR="+fixture)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			var exit *exec.ExitError
			require.ErrorAs(t, err, &exit)
			require.Equal(t, tc.code, exit.ExitCode())
			require.Empty(t, stdout.String())
			require.Empty(t, stderr.String())
		})
	}
}
