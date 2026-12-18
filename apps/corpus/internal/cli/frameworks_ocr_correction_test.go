package cli

import (
	"bytes"
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
)

func TestCorrectionExport_FailureDiagnostic(t *testing.T) {
	t.Setenv("FRAMEWORKS_WORK_DIR", "")
	t.Setenv("FRAMEWORKS_SOURCE_DIR", "")
	cfg, cfgErr := build.ConfigFromEnv()
	var out, errout bytes.Buffer
	if status := runCorrectionExport(context.Background(), []string{"example", "1", "--handoff", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}, &out, &errout, parse.Default(), cfg, cfgErr); status != 1 || out.Len() != 0 || errout.Len() == 0 {
		t.Fatalf("status %d stdout %q diagnostic %q", status, out.String(), errout.String())
	}
}
