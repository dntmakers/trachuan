package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
)

var ssoDir = func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "trachuan", "sso"), nil
}

func admissionError(err error) string {
	switch {
	case errors.Is(err, admission.ErrLegacyState):
		return "legacy state"
	case errors.Is(err, admission.ErrPaused):
		return "session paused"
	case errors.Is(err, admission.ErrWindowClosed):
		return "outside the collection window"
	case errors.Is(err, admission.ErrClock):
		return "clock check failed"
	default:
		return "session unavailable"
	}
}

func runSSO(_ context.Context, args []string, stdout, stderr io.Writer) int {
	dir, err := ssoDir()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "session unavailable")
		return 1
	}
	if err = admission.CheckLegacy(dir); err != nil {
		_, _ = fmt.Fprintln(stderr, admissionError(err))
		return 1
	}
	if len(args) == 0 || (args[0] != "init" && args[0] != "status" && args[0] != "resume") || (args[0] != "resume" && len(args) != 1) || (args[0] == "resume" && (len(args) != 2 || args[1] != "--reconciled")) {
		_, _ = fmt.Fprintln(stderr, "usage: corpus sso init|status|resume --reconciled")
		return 2
	}
	switch args[0] {
	case "init":
		if err = os.MkdirAll(dir, 0700); err == nil {
			err = admission.Initialize(dir)
		}
	case "status":
		var status admission.Status
		status, err = admission.Inspect(dir)
		if err == nil {
			err = json.NewEncoder(stdout).Encode(status)
		}
	case "resume":
		var session *admission.Session
		session, err = admission.Open(dir, admission.Config{RPS: 1, Concurrency: 1, Profile: "fixture-serial"})
		if err == nil {
			err = session.Resume(true)
			err = errors.Join(err, session.Close())
		}
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, admissionError(err))
		return 1
	}
	return 0
}
