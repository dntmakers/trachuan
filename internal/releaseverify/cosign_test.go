package releaseverify

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCosign_AcceptsVerificationArguments(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("MacBook Cosign pin is unavailable")
	}
	source := testCosignPath(t)
	if _, err := os.Stat(source); err != nil {
		t.Skip("installed Cosign is unavailable")
	}
	root := filepath.Join(t.TempDir(), "root")
	if err := os.WriteFile(root, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	var diagnostic string
	_, err := verify(context.Background(), Law, "vn", "20990101_1", testManifest(t), testBundle(t), root, func(dir string) (string, error) {
		path := filepath.Join(dir, "cosign")
		return path, stageCosign(source, path)
	}, func(ctx context.Context, path string, args []string, stdin []byte, env []string) error {
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Env = env
		cmd.Stdin = bytes.NewReader(stdin)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		diagnostic = stderr.String()
		return err
	})
	if err == nil {
		t.Fatal("invalid bundle verified")
	}
	if !strings.Contains(diagnostic, "unsupported TrustedRoot media type") {
		t.Fatalf("unexpected cosign diagnostic: %s", diagnostic)
	}
}
