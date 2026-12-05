package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"danny.vn/trachuan/internal/testwait"
)

func TestStopConnectionsSampler_ReportsProcessStatus(t *testing.T) {
	script, readErr := os.ReadFile("../../../../scripts/capacity-local.sh")
	if readErr != nil {
		t.Fatal(readErr)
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
	workerPath := filepath.Join(t.TempDir(), "worker.py")
	worker := "import os, signal, threading\nstopping = threading.Event()\nsignal.signal(signal.SIGTERM, lambda *_: stopping.set())\nopen(os.environ['READY_FILE'], 'w').close()\nstopping.wait()\n"
	if writeErr := os.WriteFile(workerPath, []byte(worker), 0600); writeErr != nil {
		t.Fatal(writeErr)
	}
	for _, test := range []struct {
		name   string
		worker string
		check  string
	}{
		{name: "success", worker: `python3 "$WORKER_PATH" &`, check: "stop_connections_sampler"},
		{name: "failure", worker: `touch "$READY_FILE"; false &`, check: "if stop_connections_sampler; then exit 1; fi"},
	} {
		t.Run(test.name, func(t *testing.T) {
			loopScript := filepath.Join(t.TempDir(), "connections-stop.sh")
			readyPath := filepath.Join(t.TempDir(), "worker.ready")
			content := "#!/usr/bin/env bash\nset -euo pipefail\n" + function + "\n" + test.worker + "\nconnections_pid=$!\nwhile [[ ! -e $READY_FILE ]]; do sleep 0.01; done\n" + test.check + "\n[[ -z $connections_pid ]]\n"
			if writeErr := os.WriteFile(loopScript, []byte(content), 0700); writeErr != nil {
				t.Fatal(writeErr)
			}
			guard := testwait.Context(t, context.Background())
			command := exec.CommandContext(guard, "bash", loopScript)
			command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			command.Env = append(os.Environ(), "WORKER_PATH="+workerPath, "READY_FILE="+readyPath)
			t.Cleanup(func() {
				if command.Process != nil {
					_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
				}
			})
			if runErr := command.Run(); runErr != nil {
				t.Fatal(runErr)
			}
		})
	}
}

func TestConnectionsSampler_TermDuringQueryStopsCleanly(t *testing.T) {
	runnerSource, readErr := os.ReadFile("../../../../scripts/capacity-connections.py")
	if readErr != nil {
		t.Fatal(readErr)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if createErr := os.Mkdir(bin, 0700); createErr != nil {
		t.Fatal(createErr)
	}
	podman := filepath.Join(bin, "podman")
	podmanSource := "#!/bin/sh\nprintf '%s' \"$$\" > \"$HUNG_PID_FILE\"\nexec sleep 30\n"
	if writeErr := os.WriteFile(podman, []byte(podmanSource), 0700); writeErr != nil {
		t.Fatal(writeErr)
	}
	runner := filepath.Join(dir, "runner.py")
	if writeErr := os.WriteFile(runner, runnerSource, 0600); writeErr != nil {
		t.Fatal(writeErr)
	}
	outputPath := filepath.Join(dir, "connections.txt")
	logPath := filepath.Join(dir, "connections.log")
	pidPath := filepath.Join(dir, "podman.pid")
	guard := testwait.Context(t, context.Background())
	command := exec.CommandContext(guard, "python3", runner, outputPath, logPath)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "HUNG_PID_FILE="+pidPath)
	t.Cleanup(func() {
		if command.Process != nil {
			_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		}
	})
	if startErr := command.Start(); startErr != nil {
		t.Fatal(startErr)
	}
	ready := time.NewTicker(10 * time.Millisecond)
	defer ready.Stop()
	for {
		if _, readErr := os.Stat(pidPath); readErr == nil {
			break
		} else if !errors.Is(readErr, os.ErrNotExist) {
			t.Fatal(readErr)
		}
		select {
		case <-guard.Done():
			t.Fatal("query command did not start")
		case <-ready.C:
		}
	}
	if signalErr := command.Process.Signal(syscall.SIGTERM); signalErr != nil {
		t.Fatal(signalErr)
	}
	if waitErr := command.Wait(); waitErr != nil {
		t.Fatal(waitErr)
	}
	output, readErr := os.ReadFile(outputPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(output) != 0 {
		t.Fatalf("stopped query wrote a sample: %q", output)
	}
	if _, readErr = os.Stat(logPath); !errors.Is(readErr, os.ErrNotExist) {
		t.Fatalf("normal stop wrote a failure log: %v", readErr)
	}
	pidText, readErr := os.ReadFile(pidPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	pid, parseErr := strconv.Atoi(string(pidText))
	if parseErr != nil {
		t.Fatal(parseErr)
	}
	if signalErr := syscall.Kill(pid, 0); !errors.Is(signalErr, syscall.ESRCH) {
		t.Fatalf("stopped query process still exists: %v", signalErr)
	}
}

func TestConnectionsSampler_BoundsCommandOutputAndTime(t *testing.T) {
	runnerSource, readErr := os.ReadFile("../../../../scripts/capacity-connections.py")
	if readErr != nil {
		t.Fatal(readErr)
	}
	cases := []struct {
		name     string
		command  string
		category string
		exitCode string
	}{
		{name: "malformed stdout", command: "printf 'not-a-count\\nsensitive-output\\n'; printf 'sensitive-stderr\\n' >&2", category: "invalid-output", exitCode: "65"},
		{name: "command failure", command: "printf 'sensitive-stderr\\n' >&2; exit 23", category: "command", exitCode: "23"},
		{name: "oversized stdout", command: "printf '%100s\\n' x", category: "output-limit", exitCode: "75"},
		{name: "hung command", command: "printf '%s' \"$$\" > \"$HUNG_PID_FILE\"; exec sleep 30", category: "timeout", exitCode: "124"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			if createErr := os.Mkdir(bin, 0700); createErr != nil {
				t.Fatal(createErr)
			}
			podman := filepath.Join(bin, "podman")
			if writeErr := os.WriteFile(podman, []byte("#!/bin/sh\n"+test.command+"\n"), 0700); writeErr != nil {
				t.Fatal(writeErr)
			}
			runner := filepath.Join(dir, "runner.py")
			if writeErr := os.WriteFile(runner, runnerSource, 0600); writeErr != nil {
				t.Fatal(writeErr)
			}
			outputPath := filepath.Join(dir, "connections.txt")
			logPath := filepath.Join(dir, "connections.log")
			pidPath := filepath.Join(dir, "podman.pid")
			command := exec.Command("python3", runner, outputPath, logPath)
			command.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "HUNG_PID_FILE="+pidPath)
			output, runErr := command.CombinedOutput()
			if runErr == nil {
				t.Fatalf("runner accepted %s", test.name)
			}
			if len(output) != 0 {
				t.Fatalf("runner wrote unexpected diagnostics: %q", output)
			}
			log, readErr := os.ReadFile(logPath)
			if readErr != nil {
				t.Fatal(readErr)
			}
			want := "operation=postgres-connection-sample exit=" + test.exitCode + " category=" + test.category + "\n"
			if string(log) != want {
				t.Fatalf("failure log = %q, want %q", log, want)
			}
			if strings.Contains(string(log), "sensitive") {
				t.Fatal("failure log contains subprocess output")
			}
			if test.name == "hung command" {
				pidText, readErr := os.ReadFile(pidPath)
				if readErr != nil {
					t.Fatal(readErr)
				}
				pid, parseErr := strconv.Atoi(string(pidText))
				if parseErr != nil {
					t.Fatal(parseErr)
				}
				if signalErr := syscall.Kill(pid, 0); !errors.Is(signalErr, syscall.ESRCH) {
					t.Fatalf("hung command process still exists: %v", signalErr)
				}
			}
		})
	}
}
