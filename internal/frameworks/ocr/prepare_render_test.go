package ocr

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/pdftext"
)

type fakePrepareRenderer struct {
	dir          string
	info, raster string
	pages        [][]byte
	rendered     bool
	calls        int
	cleaned      bool
	renderErr    error
}

func (r *fakePrepareRenderer) Preflight(context.Context) error { return nil }
func (r *fakePrepareRenderer) Versions(context.Context) (string, string, error) {
	return r.info, r.raster, nil
}
func (r *fakePrepareRenderer) RenderJPEG(_ context.Context, _ []byte, _ int) ([]string, func(), error) {
	r.rendered = true
	r.calls++
	if r.renderErr != nil {
		return nil, func() { r.cleaned = true }, r.renderErr
	}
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
	for _, versions := range [][2]string{{"26.11.0", "26.11.0"}, {"26.12.0", "26.11.0"}, {"26.11.0", "26.12.0"}} {
		r := &fakePrepareRenderer{dir: t.TempDir(), info: versions[0], raster: versions[1]}
		if _, err := RenderVisionPages(context.Background(), r, []byte("pdf"), 1); err == nil || r.rendered {
			t.Fatalf("accepted renderer versions %v", versions)
		}
	}
}
func TestPrepareRender_CurrentPoppler(t *testing.T) {
	var imageData bytes.Buffer
	if err := jpeg.Encode(&imageData, image.NewGray(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	r := &fakePrepareRenderer{dir: t.TempDir(), info: "26.12.0", raster: "26.12.0", pages: [][]byte{imageData.Bytes()}}
	pages, err := RenderVisionPages(context.Background(), r, []byte("pdf"), 1)
	if err != nil {
		t.Fatal(err)
	}
	pages.Close()
}

func TestPrepareRender_CountErrorAndCancellation(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		if cancelled {
			cancel()
		}
		r := &fakePrepareRenderer{info: pdftext.Version, raster: pdftext.Version, renderErr: pdftext.ErrRenderedPageCount}
		_, err := RenderVisionPages(ctx, r, []byte("pdf"), 1)
		cancel()
		want := pdftext.ErrRenderedPageCount
		if cancelled {
			want = context.Canceled
		}
		if !errors.Is(err, want) || !r.cleaned {
			t.Fatalf("cancelled=%t error=%v cleaned=%t", cancelled, err, r.cleaned)
		}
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
	r := &fakePrepareRenderer{dir: t.TempDir(), info: "26.12.0", raster: "26.12.0", pages: [][]byte{a.Bytes(), b.Bytes()}}
	got, err := RenderVisionPages(context.Background(), r, []byte("pdf"), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	for i, want := range r.pages {
		page, release, readErr := got.read(i)
		if readErr != nil || !bytes.Equal(page, want) {
			t.Fatalf("page %d: %v", i, readErr)
		}
		release()
	}
	if r.cleaned {
		t.Fatal("renderer scratch cleaned before page use")
	}
}

type countedVisionPages struct {
	pages             [][]byte
	outstanding, peak int
	reads             []int
}

func (p *countedVisionPages) count() int           { return len(p.pages) }
func (p *countedVisionPages) sourceSHA256() string { return strings.Repeat("a", 64) }
func (p *countedVisionPages) reference(i int) (fileReference, error) {
	return fileReference{SHA256: hashLine(p.pages[i]), Size: int64(len(p.pages[i]))}, nil
}
func (p *countedVisionPages) read(i int) ([]byte, func(), error) {
	p.reads[i]++
	p.outstanding++
	if p.outstanding > p.peak {
		p.peak = p.outstanding
	}
	data := bytes.Clone(p.pages[i])
	return data, func() { p.outstanding-- }, nil
}
func TestPrepareVision_RetainsAtMostTwoPages(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	pages := &countedVisionPages{pages: prepareVisionImages(t), reads: make([]int, 2)}
	run := func() error {
		return prepareVisionSource(context.Background(), managed, work, reg, cap, googleTermsID, pages, 2, 0, false, func() time.Time { return *now }, client)
	}
	check := func(want int) {
		t.Helper()
		if pages.outstanding != 0 || pages.peak > 1 {
			t.Fatalf("outstanding=%d peak=%d", pages.outstanding, pages.peak)
		}
		for i, reads := range pages.reads {
			if reads != want {
				t.Fatalf("page %d read %d times, want %d", i, reads, want)
			}
		}
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
		t.Fatal(err)
	}
	check(3)
	if err := run(); err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
		t.Fatal(err)
	}
	check(5)
	if err := os.WriteFile(filepath.Join(onlyVisionBundle(t, work), "pages.jsonl"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") {
		t.Fatal(err)
	}
	check(7)
}
