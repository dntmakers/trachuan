package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStopConnectionsSampler_ReportsProcessStatus(t *testing.T) {
	script, err := os.ReadFile("../../../../scripts/capacity-local.sh")
	if err != nil {
		t.Fatal(err)
	}
	text := string(script)
	start := strings.Index(text, "stop_connections_sampler() {")
	if start < 0 {
		t.Fatal("connections sampler stop function missing")
	}
	end := strings.Index(text[start:], "\n}")
	if end < 0 {
		t.Fatal("connections sampler stop function end missing")
	}
	function := text[start : start+end+2]
	for _, test := range []struct {
		name   string
		worker string
		check  string
	}{
		{name: "success", worker: "connections_child() { while [[ ! -e \"$connections_stop\" ]]; do :; done; }\nconnections_child &", check: "stop_connections_sampler"},
		{name: "failure", worker: "false &", check: "if stop_connections_sampler; then exit 1; fi"},
	} {
		t.Run(test.name, func(t *testing.T) {
			loopScript := filepath.Join(t.TempDir(), "connections-stop.sh")
			stopPath := filepath.Join(t.TempDir(), "connections.stop")
			content := "#!/usr/bin/env bash\nset -euo pipefail\nconnections_stop=" + stopPath + "\n" + function + "\n" + test.worker + "\nconnections_pid=$!\n" + test.check + "\n[[ -z $connections_pid ]]\n"
			if err := os.WriteFile(loopScript, []byte(content), 0700); err != nil {
				t.Fatal(err)
			}
			if err := exec.Command("bash", loopScript).Run(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestConnectionsSampler_StopsOnQueryFailure(t *testing.T) {
	script, err := os.ReadFile("../../../../scripts/capacity-local.sh")
	if err != nil {
		t.Fatal(err)
	}
	text := string(script)
	start := strings.Index(text, "connections_sampler() {")
	if start < 0 {
		t.Fatal("connections sampler function missing")
	}
	end := strings.Index(text[start:], "\n}")
	if end < 0 {
		t.Fatal("connections sampler function end missing")
	}
	function := text[start : start+end+2]
	bin := t.TempDir()
	podman := filepath.Join(bin, "podman")
	if err := os.WriteFile(podman, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	stopPath := filepath.Join(t.TempDir(), "connections.stop")
	loopScript := filepath.Join(t.TempDir(), "connections-loop.sh")
	content := "#!/usr/bin/env bash\nset -euo pipefail\nconnections_stop=" + stopPath + "\n" + function + "\nconnections_sampler\n"
	if err := os.WriteFile(loopScript, []byte(content), 0700); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("bash", loopScript)
	command.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := command.Run(); err == nil {
		t.Fatal("connections sampler accepted a failed PostgreSQL query")
	}
}
