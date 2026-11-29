package ocr

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type fakePrepareRenderer struct {
	dir          string
	info, raster string
	pages        [][]byte
	rendered     bool
	cleaned      bool
}

func (r *fakePrepareRenderer) Preflight(context.Context) error { return nil }
func (r *fakePrepareRenderer) Versions(context.Context) (string, string, error) {
	return r.info, r.raster, nil
}
func (r *fakePrepareRenderer) RenderJPEG(_ context.Context, _ []byte, _ int) ([]string, func(), error) {
	r.rendered = true
	var paths []string
	for i, b := range r.pages {
		p := filepath.Join(r.dir, string(rune('a'+i)))
		if err := os.WriteFile(p, b, 0600); err != nil {
			return nil, nil, err
		}
		paths = append(paths, p)
	}
	return paths, func() { r.cleaned = true }, nil
}
func TestPrepareRender_RejectsVersionMismatch(t *testing.T) {
	r := &fakePrepareRenderer{dir: t.TempDir(), info: "26.11.0", raster: "26.10.0"}
	if _, err := RenderVisionPages(context.Background(), r, []byte("pdf"), 1); err == nil || r.rendered {
		t.Fatal("accepted renderer version mismatch")
	}
}
func TestPrepareRender_PreservesPageOrder(t *testing.T) {
	var a, b bytes.Buffer
	if err := jpeg.Encode(&a, image.NewGray(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 2, 1)), nil); err != nil {
		t.Fatal(err)
	}
	r := &fakePrepareRenderer{dir: t.TempDir(), info: "26.11.0", raster: "26.11.0", pages: [][]byte{a.Bytes(), b.Bytes()}}
	got, err := RenderVisionPages(context.Background(), r, []byte("pdf"), 2)
	if err != nil || !reflect.DeepEqual(got, r.pages) {
		t.Fatalf("rendered pages: %v", err)
	}
	if r.cleaned {
		t.Fatal("renderer scratch cleaned before page use")
	}
}
