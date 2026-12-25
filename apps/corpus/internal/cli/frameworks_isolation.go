package cli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"danny.vn/trachuan/internal/builderurl"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/output"
	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func runFrameworkIsolated(ctx context.Context, args []string, out, errout io.Writer) int {
	unix.Umask(0077)
	var exportOutput, exportErrors bytes.Buffer
	isExport := runIDCommand(args) != nil
	gateOut, gateErr := out, errout
	if isExport {
		gateOut, gateErr = &exportOutput, &exportErrors
	}
	gate := output.New(gateOut, gateErr, len(args) > 0 && args[0] == "build")
	workInput := os.Getenv("FRAMEWORKS_WORK_DIR")
	work := resolvedWorkRoot(workInput)
	if IsFrameworksProof(args) {
		root, err := releaseverify.OpenPrivateDirectory(workInput)
		if err != nil || work != workInput {
			work = ""
		}
		if root != nil {
			_ = root.Close()
		}
	}
	defer func() {
		gate.Close()
		if !IsFrameworksProof(args) {
			_ = writeFrameworkDiagnostics(work, append(gate.Diagnostics(), exportErrors.Bytes()...))
		}
	}()
	var coreLimit unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_CORE, &coreLimit); err != nil {
		_, _ = fmt.Fprintln(gate.Stderr(), err)
		return 1
	}
	coreLimit.Cur = 0
	if err := unix.Setrlimit(unix.RLIMIT_CORE, &coreLimit); err != nil {
		_, _ = fmt.Fprintln(gate.Stderr(), err)
		return 1
	}
	if len(args) == 3 && args[0] == "ocr" && args[1] == "--abandon" && !canonicalWorkInput(work, workInput) {
		gate.Classify(true)
		_, _ = fmt.Fprintln(gate.Stderr(), "OCR work root is not canonical")
		return 1
	}
	path, err := os.Executable()
	if err != nil {
		_, _ = fmt.Fprintln(gate.Stderr(), err)
		return 1
	}
	token := make([]byte, 16)
	if _, err = rand.Read(token); err != nil {
		_, _ = fmt.Fprintln(gate.Stderr(), err)
		return 1
	}
	cmd := exec.CommandContext(ctx, path, append([]string{"frameworks"}, args...)...)
	cmd.Env = frameworkChildEnv(args, os.Environ(), work, hex.EncodeToString(token))
	status := runFrameworkProcess(ctx, cmd, gate, token)
	if !isExport || status != 0 {
		return status
	}
	data := exportOutput.Bytes()
	if len(data) != 33 || data[32] != '\n' {
		return 1
	}
	for _, c := range data[:32] {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return 1
		}
	}
	if _, err = out.Write(data); err != nil {
		return 1
	}
	return 0
}

func canonicalWorkInput(resolved, input string) bool {
	if resolved == input {
		return true
	}
	if filepath.IsAbs(input) {
		return false
	}
	cwd, err := os.Getwd()
	if err != nil {
		return false
	}
	realCwd, err := filepath.EvalSymlinks(cwd)
	return err == nil && resolved == strings.TrimSuffix(realCwd, "/")+"/"+input
}

func frameworkChildEnv(args, environ []string, work, token string) []string {
	substitute := work != "" || IsFrameworksProof(args)
	tmpDir := ""
	if work != "" {
		if checkedTmp, err := build.CheckedDirectory(filepath.Join(work, "tmp")); err == nil && strings.HasPrefix(checkedTmp, work+string(filepath.Separator)) {
			tmpDir = checkedTmp
		}
	}
	canonicalURL := ""
	for _, entry := range environ {
		if raw, ok := strings.CutPrefix(entry, "CORPUS_BUILDER_DATABASE_URL="); ok && raw != "" {
			if canon, err := builderurl.Canonical(raw); err == nil {
				canonicalURL = canon
			}
			break
		}
	}
	var env []string
	for _, entry := range environ {
		if strings.HasPrefix(entry, output.ChildEnvName()+"=") {
			continue
		}
		if substitute && strings.HasPrefix(entry, "FRAMEWORKS_WORK_DIR=") {
			continue
		}
		if tmpDir != "" && strings.HasPrefix(entry, "TMPDIR=") {
			continue
		}
		if canonicalURL != "" && (strings.HasPrefix(entry, "CORPUS_BUILDER_DATABASE_URL=") || strings.HasPrefix(entry, "PG")) {
			continue
		}
		env = append(env, entry)
	}
	if substitute {
		env = append(env, "FRAMEWORKS_WORK_DIR="+work)
	}
	if tmpDir != "" {
		env = append(env, "TMPDIR="+tmpDir)
	}
	if canonicalURL != "" {
		env = append(env, "CORPUS_BUILDER_DATABASE_URL="+canonicalURL)
	}
	return append(env, output.ChildEnvName()+"="+token)
}

func runFrameworkProcess(ctx context.Context, cmd *exec.Cmd, gate *output.Gate, token []byte) int {
	if ctx.Err() != nil {
		return 1
	}
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		_, _ = fmt.Fprintln(gate.Stderr(), err)
		return 1
	}
	unix.CloseOnExec(fds[0])
	unix.CloseOnExec(fds[1])
	reader := os.NewFile(uintptr(fds[0]), "classification parent")
	writer := os.NewFile(uintptr(fds[1]), "classification child")
	defer func() { _ = reader.Close() }()
	if _, err = reader.Write(token); err != nil {
		_ = writer.Close()
		_, _ = fmt.Fprintln(gate.Stderr(), err)
		return 1
	}
	cmd.ExtraFiles = []*os.File{writer}
	if cmd.Cancel != nil {
		cmd.Cancel = func() error {
			var cause interface{ Signal() os.Signal }
			sig := os.Signal(syscall.SIGTERM)
			if errors.As(context.Cause(ctx), &cause) && (cause.Signal() == syscall.SIGINT || cause.Signal() == syscall.SIGTERM) {
				sig = cause.Signal()
			}
			return cmd.Process.Signal(sig)
		}
		cmd.WaitDelay = 0
	}
	cmd.Stdout = gate.Stdout()
	cmd.Stderr = gate.Stderr()
	if err = cmd.Start(); err != nil {
		_ = writer.Close()
		_, _ = fmt.Fprintln(gate.Stderr(), err)
		return 1
	}
	_ = writer.Close()
	if relay, ok := ctx.Value(frameworksSignalRelayKey{}).(*frameworksSignalRelay); ok {
		relay.bind(cmd.Process)
		defer relay.unbind()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		line, readErr := bufio.NewReader(io.LimitReader(reader, 16)).ReadString('\n')
		if readErr != nil {
			return
		}
		switch line {
		case "public\n":
			gate.Classify(false)
		case "private\n":
			gate.Classify(true)
		}
	}()
	err = cmd.Wait()
	<-done
	if gate.Err() != nil {
		return 1
	}
	if err == nil || cmd.ProcessState != nil && cmd.ProcessState.Success() && ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
		return exit.ExitCode()
	}
	_, _ = fmt.Fprintln(gate.Stderr(), err)
	return 1
}
