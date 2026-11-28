package releasefetch

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type runner func(context.Context, string, []string, []string, io.Writer) error
type transport struct {
	path, kind string
	env        []string
	check      func(string) error
	run        runner
}

func (c transport) version(ctx context.Context) error {
	if err := c.check(c.path); err != nil {
		return errors.New("invalid transport executable")
	}
	versionArgs := []string{"version"}
	if c.kind == "aws" {
		versionArgs = []string{"--version"}
	}
	var version bytes.Buffer
	deadline, cancel := context.WithTimeout(ctx, 30*time.Second)
	err := c.run(deadline, c.path, versionArgs, c.env, &boundedWriter{out: &version, remaining: 4096})
	cancel()
	if err != nil {
		return errors.New("transport version check failed")
	}
	text := version.String()
	valid := false
	switch c.kind {
	case "oras":
		seen := false
		for _, line := range strings.Split(text, "\n") {
			fields := strings.Fields(line)
			if len(fields) > 0 && fields[0] == "Version:" {
				if seen || len(fields) != 2 || fields[1] != "1.3.6" {
					return errors.New("unsupported transport version")
				}
				seen, valid = true, true
			}
		}
	case "aws":
		valid = regexp.MustCompile(`^aws-cli/2\.[0-9]+\.[0-9]+(?:\s|$)`).MatchString(text)
	}
	if !valid {
		return errors.New("unsupported transport version")
	}
	return c.check(c.path)
}
func (c transport) call(ctx context.Context, args []string, out io.Writer) error {
	if err := c.version(ctx); err != nil {
		return err
	}
	deadline, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := c.run(deadline, c.path, args, c.env, out); err != nil {
		return errors.New("transport command failed")
	}
	return nil
}

type boundedWriter struct {
	out       io.Writer
	remaining int64
}

func (w *boundedWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.remaining {
		return 0, errors.New("output exceeds limit")
	}
	n, err := w.out.Write(data)
	w.remaining -= int64(n)
	return n, err
}
func runCommand(ctx context.Context, path string, args, env []string, out io.Writer) error {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = env
	cmd.Stdout = out
	return cmd.Run()
}
