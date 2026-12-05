//go:build integration && faultinject

package proof

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/testtemporal"
	"danny.vn/trachuan/internal/testwait"
)

func TestWorkerLogs_AreAttributedToEachProof(t *testing.T) {
	if os.Getenv("PROOF_WORKER_LOG_CHILD") == "1" {
		binary := filepath.Join(t.TempDir(), "worker")
		if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '%s-out\\n' \"$CORPUS_FAULT\"\nprintf '%s-err\\n' \"$CORPUS_FAULT\" >&2\n[ \"$CORPUS_FAULT\" = passing ]\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Setenv("CORPUS_PROOF_BINARY", binary); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"passing", "failing"} {
			t.Run(name, func(t *testing.T) {
				proofBudget(t, true)
				h := &harness{t: t, ctx: testwait.Context(t, context.Background()), root: t.TempDir(), server: testtemporal.Server(t), gateway: newGateway(t)}
				h.startWorker(name)
				err := <-h.workerDone
				h.worker = nil
				if name == "failing" {
					if err == nil {
						t.Error("worker unexpectedly succeeded")
					}
					t.Error("intentional failure")
				} else if err != nil {
					t.Errorf("worker failed: %v", err)
				}
			})
		}
		return
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(testwait.Context(t, context.Background()), "go", "tool", "test2json", binary, "-test.v=test2json", "-test.run=^TestWorkerLogs_AreAttributedToEachProof$")
	cmd.Env = append(os.Environ(), "PROOF_WORKER_LOG_CHILD=1")
	out, err := cmd.Output()
	if err == nil {
		t.Fatal("child test unexpectedly succeeded")
	}
	var logs = make(map[string]string)
	decoder := json.NewDecoder(bytes.NewReader(out))
	for decoder.More() {
		var event struct {
			Test   string
			Output string
		}
		if err := decoder.Decode(&event); err != nil {
			t.Fatal(err)
		}
		logs[event.Test] += event.Output
	}
	failing := logs["TestWorkerLogs_AreAttributedToEachProof/failing"]
	passing := logs["TestWorkerLogs_AreAttributedToEachProof/passing"]
	for _, token := range []string{"failing-out", "failing-err", "intentional failure"} {
		if !strings.Contains(failing, token) {
			t.Errorf("failing proof log missing %q: %s", token, failing)
		}
	}
	for _, token := range []string{"passing-out", "passing-err"} {
		if strings.Contains(failing, token) || !strings.Contains(passing, token) {
			t.Errorf("worker output %q attributed incorrectly: failing=%q passing=%q", token, failing, passing)
		}
	}
}
