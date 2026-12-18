package ocr

import (
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/registry"
)

type scratchRenderer struct {
	tempDir string
	dir     string
}

func (*scratchRenderer) Preflight(context.Context) error { return nil }
func (*scratchRenderer) Versions(context.Context) (string, string, error) {
	return "26.12.0", "26.12.0", nil
}
func (r *scratchRenderer) RenderJPEG(_ context.Context, _ []byte, _ int) ([]string, func(), error) {
	dir, err := os.MkdirTemp(r.tempDir, "render-")
	if err != nil {
		return nil, nil, err
	}
	r.dir = dir
	path := filepath.Join(dir, "page.jpg")
	file, err := os.Create(path)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, nil, err
	}
	err = jpeg.Encode(file, image.NewGray(image.Rect(0, 0, 1, 1)), nil)
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		_ = os.RemoveAll(dir)
		if err != nil {
			return nil, nil, err
		}
		return nil, nil, closeErr
	}
	return []string{path}, func() { _ = os.RemoveAll(dir) }, nil
}

func TestLocalGate_ScratchUnderWorkRootWithoutGlobalTMPDIR(t *testing.T) {
	root := t.TempDir()
	source, work := filepath.Join(root, "source"), filepath.Join(root, "work")
	for _, dir := range []string{source, work} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	parentTmp := filepath.Join(root, "parent-tmp")
	if err := os.Mkdir(parentTmp, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", parentTmp)
	cfg := build.Config{
		SourceDir:    source,
		WorkDir:      work,
		RegistryPath: filepath.Join(root, "sources", "frameworks.yaml"),
	}
	prepared, err := build.PrepareConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("TMPDIR"); got != parentTmp {
		t.Fatalf("PrepareConfig mutated TMPDIR: got %q, want %q", got, parentTmp)
	}
	renderer := &scratchRenderer{tempDir: prepared.TempDir}
	_, _ = (CaptureService{Renderer: renderer}).LocalGate(context.Background(), prepared, &registry.Registry{}, nil, nil)
	if got := os.Getenv("TMPDIR"); got != parentTmp {
		t.Fatalf("LocalGate mutated TMPDIR: got %q, want %q", got, parentTmp)
	}
	pages, err := RenderVisionPages(context.Background(), renderer, []byte("synthetic PDF"), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer pages.Close()
	resolved, err := filepath.EvalSymlinks(renderer.dir)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := filepath.EvalSymlinks(prepared.TempDir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resolved, expected+string(filepath.Separator)) {
		t.Fatalf("scratch %s outside temp dir %s", resolved, expected)
	}
}
