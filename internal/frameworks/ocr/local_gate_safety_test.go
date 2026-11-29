package ocr

import (
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type scratchRenderer struct{ dir string }

func (*scratchRenderer) Preflight(context.Context) error { return nil }
func (*scratchRenderer) Versions(context.Context) (string, string, error) {
	return "26.11.0", "26.11.0", nil
}
func (r *scratchRenderer) RenderJPEG(_ context.Context, _ []byte, _ int) ([]string, func(), error) {
	dir, err := os.MkdirTemp("", "render-")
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

func TestLocalGate_ScratchUnderWorkRoot(t *testing.T) {
	root := t.TempDir()
	source, work := filepath.Join(root, "source"), filepath.Join(root, "work")
	for _, dir := range []string{source, work} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", root)
	t.Setenv("TMPDIR", root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", source)
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	_, _ = (CaptureService{}).LocalGate(context.Background(), &registry.Registry{}, nil, nil)
	renderer := &scratchRenderer{}
	pages, err := RenderVisionPages(context.Background(), renderer, []byte("synthetic PDF"), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer pages.Close()
	resolved, err := filepath.EvalSymlinks(renderer.dir)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := filepath.EvalSymlinks(work)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resolved, expected+string(filepath.Separator)) {
		t.Fatalf("scratch %s outside work %s", resolved, expected)
	}
}
