package ocr

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"io"
	"os"
)

type VisionRenderer interface {
	Preflight(context.Context) error
	Versions(context.Context) (string, string, error)
	RenderJPEG(context.Context, []byte, int) ([]string, func(), error)
}

type visionPages interface {
	count() int
	read(int) ([]byte, func(), error)
	reference(int) (fileReference, error)
}

type memoryVisionPages [][]byte

func (p memoryVisionPages) count() int                         { return len(p) }
func (p memoryVisionPages) read(i int) ([]byte, func(), error) { return p[i], func() {}, nil }
func (p memoryVisionPages) reference(i int) (fileReference, error) {
	return fileReference{SHA256: hashLine(p[i]), Size: int64(len(p[i]))}, nil
}

type RenderedVisionPages struct {
	paths   []string
	refs    []fileReference
	cleanup func()
}

func (p *RenderedVisionPages) count() int { return len(p.paths) }
func (p *RenderedVisionPages) reference(i int) (fileReference, error) {
	if p == nil || i < 0 || i >= len(p.refs) || p.cleanup == nil {
		return fileReference{}, errors.New("invalid rendered page")
	}
	return p.refs[i], nil
}
func (p *RenderedVisionPages) read(i int) ([]byte, func(), error) {
	if i < 0 || i >= len(p.paths) || p.cleanup == nil {
		return nil, nil, errors.New("invalid rendered page")
	}
	data, err := readRenderedPage(p.paths[i])
	if err != nil || int64(len(data)) != p.refs[i].Size || hashLine(data) != p.refs[i].SHA256 {
		return nil, nil, errors.New("rendered page changed")
	}
	return data, func() {}, nil
}
func (p *RenderedVisionPages) Close() {
	if p != nil && p.cleanup != nil {
		p.cleanup()
		p.cleanup = nil
	}
}

func readRenderedPage(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot read rendered page")
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxPageBytes+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil || len(data) == 0 || len(data) > maxPageBytes {
		return nil, errors.New("invalid rendered page size")
	}
	return data, nil
}

var errRenderedPageCount = errors.New("invalid Vision rendered page count")

func RenderVisionPages(ctx context.Context, renderer VisionRenderer, pdf []byte, count int) (_ *RenderedVisionPages, result error) {
	if renderer == nil || count < 1 || count > maxPages {
		return nil, errors.New("invalid Vision renderer input")
	}
	if err := renderer.Preflight(ctx); err != nil {
		return nil, err
	}
	info, raster, err := renderer.Versions(ctx)
	if err != nil {
		return nil, err
	}
	recipe, err := decodeVisionRecipeForRender()
	if err != nil || info != recipe.RendererVersion || raster != recipe.RendererVersion {
		return nil, errors.New("vision renderer version mismatch")
	}
	paths, cleanup, err := renderer.RenderJPEG(ctx, pdf, count)
	if err != nil {
		if cleanup != nil {
			cleanup()
		}
		return nil, err
	}
	if cleanup == nil {
		return nil, errors.New("invalid Vision rendered pages")
	}
	if len(paths) != count {
		cleanup()
		return nil, errRenderedPageCount
	}
	pages := &RenderedVisionPages{paths: paths, refs: make([]fileReference, count), cleanup: cleanup}
	defer func() {
		if result != nil {
			pages.Close()
		}
	}()
	for i, path := range paths {
		data, readErr := readRenderedPage(path)
		if readErr != nil {
			return nil, readErr
		}
		cfg, decodeErr := jpeg.DecodeConfig(bytes.NewReader(data))
		if decodeErr != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 3000 || cfg.Height > 3000 {
			return nil, errors.New("invalid rendered page")
		}
		if _, decodeErr = jpeg.Decode(bytes.NewReader(data)); decodeErr != nil {
			return nil, errors.New("invalid rendered page")
		}
		pages.refs[i] = fileReference{SHA256: hashLine(data), Size: int64(len(data))}
	}
	return pages, nil
}

func decodeVisionRecipeForRender() (visionRecipe, error) {
	data, _, err := encodeVisionRecipe()
	if err != nil {
		return visionRecipe{}, err
	}
	return decodeVisionRecipe(data)
}
