package build

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"sync"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/pdftext"
)

type PDFExtractor interface {
	Extract(context.Context, []byte, bool, bool) (parse.PDFInputs, error)
}

type LazyPDFRuntime struct {
	ctx       context.Context
	once      sync.Once
	extractor *pdftext.Extractor
	err       error
}

func NewLazyPDFRuntime(ctx context.Context) *LazyPDFRuntime { return &LazyPDFRuntime{ctx: ctx} }

func (r *LazyPDFRuntime) get() (*pdftext.Extractor, error) {
	r.once.Do(func() { r.extractor, r.err = pdftext.NewExtractor(r.ctx, pdftext.NewLimiter()) })
	return r.extractor, r.err
}

func (r *LazyPDFRuntime) RuntimeIdentity() string {
	e, err := r.get()
	if err != nil {
		return ""
	}
	return e.RuntimeIdentity()
}

func (r *LazyPDFRuntime) VerifyRuntime(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e, err := r.get()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if ctxErr := r.ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return pdftext.ErrConfiguration
	}
	return e.VerifyRuntime(ctx)
}

func (r *LazyPDFRuntime) Extract(ctx context.Context, data []byte, layout, bbox bool) (parse.PDFInputs, error) {
	return r.ExtractWithReplacement(ctx, data, layout, bbox, 0)
}

func (r *LazyPDFRuntime) ExtractWithReplacement(ctx context.Context, data []byte, layout, bbox bool, replacement rune) (parse.PDFInputs, error) {
	if err := ctx.Err(); err != nil {
		return parse.PDFInputs{}, err
	}
	e, err := r.get()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return parse.PDFInputs{}, ctxErr
		}
		if ctxErr := r.ctx.Err(); ctxErr != nil {
			return parse.PDFInputs{}, ctxErr
		}
		return parse.PDFInputs{}, pdftext.ErrConfiguration
	}
	doc, cancel := e.Open(ctx, data)
	defer cancel()
	var inputs parse.PDFInputs
	if layout {
		inputs.Layout, err = doc.Layout()
		if err != nil {
			return inputs, err
		}
	}
	if bbox {
		if replacement != 0 {
			inputs.BBox, inputs.Replacements, err = doc.BBoxWithReplacement(replacement)
		} else {
			inputs.BBox, err = doc.BBox()
		}
	}
	return inputs, err
}

func ParseSource(ctx context.Context, v registry.Framework, data []byte, extractor PDFExtractor) (*parse.Result, error) {
	return ParseSourceWithTable(ctx, v, data, extractor, nil)
}

func ParseSourceWithTable(ctx context.Context, v registry.Framework, data []byte, extractor PDFExtractor, table parse.Table) (*parse.Result, error) {
	return parseSourceWithOCR(ctx, v, data, extractor, table, nil)
}

func ParseSourceWithOCR(ctx context.Context, v registry.Framework, data []byte, extractor PDFExtractor, table parse.Table, pages []string) (*parse.Result, error) {
	return parseSourceWithOCR(ctx, v, data, extractor, table, pages)
}

func parseSourceWithOCR(ctx context.Context, v registry.Framework, data []byte, extractor PDFExtractor, table parse.Table, pages []string) (*parse.Result, error) {
	table = table.Clone()
	if err := table.Validate(); err != nil {
		return nil, err
	}
	entry, ok := table.Requirements(v.Parser)
	if !ok {
		return nil, fmt.Errorf("unknown parser")
	}
	if err := v.ValidateParserBinding(table); err != nil {
		return nil, fmt.Errorf("invalid parser configuration")
	}
	if entry.OCRPages && pages == nil {
		return nil, fmt.Errorf("OCR parser unavailable")
	}
	file, err := v.SelectedSourceWithTable(table)
	if err != nil {
		return nil, hide("select source", err)
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != file.Size || fmt.Sprintf("%x", sum) != file.SHA256 {
		return nil, fmt.Errorf("source integrity mismatch")
	}
	if v.ExpectedControls == nil || *v.ExpectedControls <= 0 {
		return nil, fmt.Errorf("expected control count unset")
	}
	expected := *v.ExpectedControls
	callbackExpected := expected
	if entry.OCRPages {
		if fmt.Sprintf("%x", sum) != entry.SourceSHA {
			return nil, fmt.Errorf("source fingerprint mismatch")
		}
		result, parseErr := table.ParsePDF(v.Parser, parse.PDFInputs{Layout: pages}, fmt.Sprintf("%x", sum), &callbackExpected)
		if parseErr != nil {
			return nil, hide("parse source", parseErr)
		}
		if validationErr := parse.ValidateOCRResult(result, &expected); validationErr != nil {
			return nil, validationErr
		}
		return result, nil
	}
	if !table.NeedsPDF(v.Parser) {
		result, parseErr := table.ParseCatalog(v.Parser, data, v.Code, v.Version, &callbackExpected)
		if parseErr != nil {
			return result, parseErr
		}
		return result, parse.ValidateCount(result, &expected)
	}
	if extractor == nil || (reflect.ValueOf(extractor).Kind() == reflect.Pointer && reflect.ValueOf(extractor).IsNil()) {
		return nil, fmt.Errorf("PDF extractor configuration error")
	}
	var inputs parse.PDFInputs
	if entry.Replacement != 0 {
		if fmt.Sprintf("%x", sum) != entry.SourceSHA {
			return nil, fmt.Errorf("source fingerprint mismatch")
		}
		replacer, ok := extractor.(interface {
			ExtractWithReplacement(context.Context, []byte, bool, bool, rune) (parse.PDFInputs, error)
		})
		if !ok {
			return nil, fmt.Errorf("PDF extractor configuration error")
		}
		inputs, err = replacer.ExtractWithReplacement(ctx, data, entry.Layout, entry.BBox, entry.Replacement)
	} else {
		inputs, err = extractor.Extract(ctx, data, entry.Layout, entry.BBox)
	}
	if errors.Is(err, pdftext.ErrConfiguration) {
		return nil, fmt.Errorf("PDF extractor configuration error")
	}
	if err != nil {
		return nil, hide("PDF extraction failed", err)
	}
	if entry.Replacement != 0 && inputs.Replacements != entry.ReplacementCount {
		return nil, fmt.Errorf("replacement count mismatch")
	}
	result, err := table.ParsePDF(v.Parser, inputs, fmt.Sprintf("%x", sum), &callbackExpected)
	if err != nil {
		return result, hide("parse source", err)
	}
	if err := parse.ValidateCount(result, &expected); err != nil {
		return result, err
	}
	return result, nil
}
