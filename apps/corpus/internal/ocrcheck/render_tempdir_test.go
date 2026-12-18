package ocrcheck

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func TestPopplerRenderer_PreflightAndVersionsUseExplicitTempDirAndEmptyPATH(t *testing.T) {
	sentinel := errors.New("edge pdfinfo lookup failed")
	rErr := &PopplerRenderer{PDFInfoErr: sentinel, TempDir: t.TempDir()}
	if err := rErr.Preflight(context.Background()); !errors.Is(err, sentinel) {
		t.Fatalf("Preflight with PDFInfoErr = %v, want %v", err, sentinel)
	}

	if runtime.GOOS != "darwin" {
		t.Skip("macOS sandbox test only")
	}
	infoPath, err := exec.LookPath("pdfinfo")
	if err != nil {
		t.Skip("pdfinfo unavailable")
	}
	ppmPath, err := exec.LookPath("pdftoppm")
	if err != nil {
		t.Skip("pdftoppm unavailable")
	}
	infoPath, err = filepath.EvalSymlinks(infoPath)
	if err != nil {
		t.Fatal(err)
	}
	ppmPath, err = filepath.EvalSymlinks(ppmPath)
	if err != nil {
		t.Fatal(err)
	}

	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	explicitTmp := filepath.Join(base, "explicit-tmp")
	if err = os.Mkdir(explicitTmp, 0700); err != nil {
		t.Fatal(err)
	}
	if _, probeErr := runCommand(context.Background(), explicitTmp, sandboxExecutable, []string{"-p", "(version 1)(allow default)", "/usr/bin/true"}, io.Discard); probeErr != nil {
		t.Skip("sandbox-exec unavailable in execution environment")
	}

	unusableParentTmp := filepath.Join(base, "nonexistent-parent-tmp")
	t.Setenv("TMPDIR", unusableParentTmp)
	t.Setenv("PATH", "")

	r := &PopplerRenderer{
		TempDir:      explicitTmp,
		PDFInfoPath:  infoPath,
		PDFToPPMPath: ppmPath,
	}
	if err = r.Preflight(context.Background()); err != nil {
		t.Fatalf("Preflight failed with empty PATH and unusable parent TMPDIR: %v", err)
	}
	vInfo, vPPM, err := r.Versions(context.Background())
	if err != nil || vInfo == "" || vPPM == "" {
		t.Fatalf("Versions failed with empty PATH and unusable parent TMPDIR: info=%q ppm=%q err=%v", vInfo, vPPM, err)
	}
	rendered, err := r.Render(context.Background(), smallPDF(), maxRequestBytes)
	if err != nil || len(rendered.Pages) != 1 {
		t.Fatalf("Render failed with empty PATH and unusable parent TMPDIR: pages=%d err=%v", len(rendered.Pages), err)
	}

	badTmp := &PopplerRenderer{
		TempDir:      unusableParentTmp,
		PDFInfoPath:  infoPath,
		PDFToPPMPath: ppmPath,
	}
	t.Setenv("TMPDIR", explicitTmp)
	if err = badTmp.Preflight(context.Background()); err == nil {
		t.Fatal("Preflight succeeded with unusable explicit TempDir")
	}
}
