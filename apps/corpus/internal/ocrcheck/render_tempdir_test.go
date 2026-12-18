package ocrcheck

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPopplerRenderer_UsesExplicitTempDir(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parentTmp := filepath.Join(base, "parent-tmp")
	childTmp := filepath.Join(base, "child-tmp")
	for _, dir := range []string{parentTmp, childTmp} {
		if err = os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", parentTmp)

	var renderDir string
	renderer := PopplerRenderer{
		TempDir: childTmp,
		tools:   &popplerTools{info: "pdfinfo", raster: "pdftoppm"},
		command: func(_ context.Context, dir, _ string, _ []string, _ io.Writer) (RenderStats, error) {
			renderDir = dir
			return RenderStats{ExitCode: 1}, renderFailed
		},
	}
	_, _ = renderer.Render(context.Background(), smallPDF(), maxRequestBytes)
	if !strings.HasPrefix(renderDir, childTmp+string(filepath.Separator)) {
		t.Fatalf("Render scratch dir %q not under %q", renderDir, childTmp)
	}

	var jpegDir string
	jpegRenderer := PopplerRenderer{
		TempDir: childTmp,
		tools:   &popplerTools{info: "pdfinfo", raster: "pdftoppm"},
		command: func(_ context.Context, dir, _ string, _ []string, _ io.Writer) (RenderStats, error) {
			jpegDir = dir
			return RenderStats{ExitCode: 1}, renderFailed
		},
	}
	_, _, _ = jpegRenderer.RenderJPEG(context.Background(), smallPDF(), 1)
	if !strings.HasPrefix(jpegDir, childTmp+string(filepath.Separator)) {
		t.Fatalf("RenderJPEG scratch dir %q not under %q", jpegDir, childTmp)
	}
	if got := os.Getenv("TMPDIR"); got != parentTmp {
		t.Fatalf("parent TMPDIR changed: got %q, want %q", got, parentTmp)
	}
}
