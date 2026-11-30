package cli

import (
	"bytes"
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestAgentImport_Output(t *testing.T) {
	var out, errout bytes.Buffer
	fn := func(context.Context, string, *registry.Registry, string, string, string, ocr.AgentExportOptions) (ocr.AgentImportResult, error) {
		return ocr.AgentImportResult{Key: "key", Verdict: "flagged", Pages: 2, Findings: 3, DroppedEqual: 1}, nil
	}
	if code := executeAgentImport(context.Background(), "work", &registry.Registry{}, "code", "1", "run", ocr.AgentExportOptions{}, &out, &errout, fn); code != 0 || out.String() != "key flagged 2 3 1\n" || errout.Len() != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errout.String())
	}
}
