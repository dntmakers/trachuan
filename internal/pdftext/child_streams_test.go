//go:build darwin

package pdftext

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestChildStreams_Captured(t *testing.T) {
	if os.Getenv("PDFTEXT_STREAM_HELPER") == "1" {
		e := &Extractor{path: "/bin/bash", runtime: testRuntime(), limiter: NewLimiter()}
		out, errout, err := e.execute(context.Background(), []string{"-c", "printf child-out; printf child-err >&2"}, nil, time.Second, 1024, 1024)
		if err != nil || string(out) != "child-out" || string(errout) != "child-err" {
			os.Exit(1)
		}
		os.Exit(0)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestChildStreams_Captured$")
	cmd.Env = append(os.Environ(), "PDFTEXT_STREAM_HELPER=1")
	out, err := cmd.CombinedOutput()
	if err != nil || len(out) != 0 {
		t.Fatalf("child leaked output %q: %v", out, err)
	}
}
