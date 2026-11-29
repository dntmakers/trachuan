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

func RenderVisionPages(ctx context.Context, renderer VisionRenderer, pdf []byte, count int) ([][]byte, error) {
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
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return nil, err
	}
	if len(paths) != count || cleanup == nil {
		return nil, errors.New("invalid Vision rendered pages")
	}
	pages := make([][]byte, 0, count)
	for _, path := range paths {
		f, openErr := os.Open(path)
		if openErr != nil {
			return nil, errors.New("cannot read rendered page")
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxPageBytes+1))
		closeErr := f.Close()
		if readErr != nil || closeErr != nil || len(data) == 0 || len(data) > maxPageBytes {
			return nil, errors.New("invalid rendered page size")
		}
		cfg, decodeErr := jpeg.DecodeConfig(bytes.NewReader(data))
		if decodeErr != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 3000 || cfg.Height > 3000 {
			return nil, errors.New("invalid rendered page")
		}
		if _, decodeErr = jpeg.Decode(bytes.NewReader(data)); decodeErr != nil {
			return nil, errors.New("invalid rendered page")
		}
		pages = append(pages, data)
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
