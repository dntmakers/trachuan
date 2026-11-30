package cli

import (
	"bytes"
	"context"
	"testing"

	"danny.vn/trachuan/internal/frameworks/ocr"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestAgentExport_Output(t *testing.T) {
	var out, errout bytes.Buffer
	export := func(context.Context, string, *registry.Registry, string, string, ocr.AgentExportOptions) (string, int, error) {
		return "0123456789abcdef0123456789abcdef", 2, nil
	}
	if code := executeAgentExport(context.Background(), "work", &registry.Registry{}, "a", "1", ocr.AgentExportOptions{}, &out, &errout, export); code != 0 || out.String() != "0123456789abcdef0123456789abcdef 2\n" || errout.Len() != 0 {
		t.Fatalf("output %d %q %q", code, out.String(), errout.String())
	}
}
