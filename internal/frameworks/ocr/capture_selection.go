package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

type captureOptions struct {
	Managed, Work string
	Renderer      VisionRenderer
}

type captureStatus struct {
	Status         string  `json:"status"`
	ManifestSHA256 *string `json:"manifest_sha256"`
}

type captureRow struct {
	SchemaVersion int           `json:"schema_version"`
	Code          string        `json:"code"`
	Version       string        `json:"version"`
	PDFSHA256     string        `json:"pdf_sha256"`
	Vision        captureStatus `json:"vision"`
	Checker       captureStatus `json:"checker"`
	visionKey     string
	checkKey      string
}

type captureEdition struct {
	row     captureRow
	edition registry.Framework
	pdf     []byte
}

func captureSelection(ctx context.Context, options *captureOptions, reg *registry.Registry, read func(registry.File) ([]byte, error), count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error)) (result []captureRow, resultErr error) {
	var renderer VisionRenderer
	if options != nil {
		renderer = options.Renderer
	}
	return captureSelectionState(ctx, options, nil, false, reg, read, count, layout, renderer)
}

func captureSelectionState(ctx context.Context, options *captureOptions, l *ledger, preopened bool, reg *registry.Registry, read func(registry.File) ([]byte, error), count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer) (result []captureRow, resultErr error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if reg == nil {
		return nil, errors.New("OCR registry missing")
	}
	var editions []registry.Framework
	for _, f := range reg.Frameworks {
		if f.Parser != "" && f.OCR != nil {
			if err := requireLegacyChecker(f); err != nil {
				return nil, err
			}
			editions = append(editions, f)
		}
	}
	sort.Slice(editions, func(i, j int) bool {
		if editions[i].Code != editions[j].Code {
			return editions[i].Code < editions[j].Code
		}
		return editions[i].Version < editions[j].Version
	})
	rows := make([]captureRow, 0, len(editions))
	opened := preopened
	defer func() {
		if l != nil && !preopened {
			if closeErr := l.Close(); closeErr != nil {
				result = nil
				resultErr = errors.Join(resultErr, closeErr)
			}
		}
	}()
	for _, f := range editions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var file *registry.File
		for i := range f.Files {
			if f.Files[i].Path == f.OCR.Source {
				file = &f.Files[i]
				break
			}
		}
		if file == nil || read == nil {
			return nil, errors.New("OCR PDF source missing")
		}
		pdf, err := read(*file)
		if err != nil {
			return nil, fmt.Errorf("read OCR PDF: %w", err)
		}
		pdfDigest := hashLine(pdf)
		if int64(len(pdf)) != file.Size || pdfDigest != file.SHA256 {
			return nil, errors.New("OCR PDF source mismatch")
		}
		if !opened {
			if options == nil {
				return nil, errors.New("OCR capture options missing")
			}
			l, err = openLedgerState(ctx, options.Managed, options.Work, time.Now, true)
			if err != nil && !errors.Is(err, errOCRNotInitialized) {
				return nil, fmt.Errorf("open OCR ledger: %w", err)
			}
			opened = true
		}
		e := captureEdition{row: captureRow{SchemaVersion: 1, Code: f.Code, Version: f.Version, PDFSHA256: pdfDigest}, edition: f, pdf: pdf}
		row, err := captureEditionSelection(ctx, l, e, reg.OCRProviderTerms, count, layout, renderer)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func captureTerm(terms map[string]registry.OCRTerms, id, provider string) (string, bool) {
	t, ok := terms[id]
	if !ok {
		return "", false
	}
	data, err := json.Marshal(t)
	if err != nil {
		return "", false
	}
	return hashLine(data), t.Provider == provider && registry.ValidateOCRTerms(map[string]registry.OCRTerms{id: t}) == nil
}

func captureDirectory(work, kind, key string) (string, bool, error) {
	parent := filepath.Join(work, "ocr", kind)
	dir, err := releaseverify.OpenPrivateDirectory(parent)
	if err != nil {
		status, failure := captureFailure(err, true)
		return "", status != "missing", failure
	}
	if err = dir.Close(); err != nil {
		return "", false, err
	}
	path := filepath.Join(parent, key)
	dir, err = releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		status, failure := captureFailure(err, true)
		return path, status != "missing", failure
	}
	if err = dir.Close(); err != nil {
		return "", false, err
	}
	return path, true, nil
}

func captureFailure(err error, directory bool) (string, error) {
	if errors.Is(err, releaseverify.ErrUnsafePath) || errors.Is(err, releaseverify.ErrPrivateIO) || errors.Is(err, releaseverify.ErrPrivateAncestorMissing) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "", err
	}
	if directory {
		if errors.Is(err, fs.ErrNotExist) {
			return "missing", nil
		}
		return "", err
	}
	return "invalid", nil
}

func captureProofError(l *ledger, err error) error {
	_, failure := captureFailure(err, false)
	if failure != nil {
		return failure
	}
	if err = l.verifyState(l.head, len(l.records), l.head, uint64(len(l.records)-1)); err != nil {
		return fmt.Errorf("verify OCR ledger state: %w", err)
	}
	return nil
}

func captureEditionSelection(ctx context.Context, l *ledger, e captureEdition, terms map[string]registry.OCRTerms, count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer) (captureRow, error) {
	r := e.row
	if err := requireLegacyChecker(e.edition); err != nil {
		return r, err
	}
	visionTerms, visionOK := captureTerm(terms, e.edition.OCR.VisionTerms, "google-vision")
	checkTerms, checkOK := captureTerm(terms, e.edition.OCR.CheckerTerms, "claude")
	r.Vision.Status, r.Checker.Status = "missing", "missing"
	if !visionOK {
		r.Vision.Status = "invalid"
	}
	if !checkOK {
		r.Checker.Status = "invalid"
	}
	if l == nil || visionTerms == "" || (!visionOK && !checkOK) {
		return r, nil
	}
	_, recipe, err := encodeVisionRecipe()
	if err != nil {
		return r, err
	}
	key, err := (visionBundleKey{Code: r.Code, Version: r.Version, PDF: r.PDFSHA256, Recipe: recipe, Terms: visionTerms}).digest()
	if err != nil {
		return r, err
	}
	r.visionKey = key
	path, exists, err := captureDirectory(l.work, "vision", key)
	if err != nil || !exists {
		return r, err
	}
	r.Vision.Status = "invalid"
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return r, err
	}
	data, err := readPrivateAt(dir, "manifest.json", 1024*1024)
	closeErr := dir.Close()
	if closeErr != nil {
		return r, closeErr
	}
	if err != nil {
		_, failure := captureFailure(err, false)
		return r, failure
	}
	manifest, err := decodeVisionManifest(data)
	if err != nil || manifest.Code != r.Code || manifest.Version != r.Version || manifest.PDFSHA256 != r.PDFSHA256 || manifest.TermsID != e.edition.OCR.VisionTerms || manifest.TermsSHA256 != visionTerms || manifest.Recipe.SHA256 != recipe {
		return r, nil
	}
	digest := hashLine(data)
	if visionOK {
		if err = verifyVisionBundle(l, key, terms); err == nil {
			if count == nil || layout == nil {
				return r, errors.New("OCR eligibility runtime missing")
			}
			eligibility, eligibilityErr := CheckEligibility(ctx, e.pdf, count, layout)
			if eligibilityErr != nil {
				return r, eligibilityErr
			}
			if eligibility.Eligible && eligibility.PageCount == len(manifest.Images) {
				rendered, renderErr := RenderVisionPages(ctx, renderer, e.pdf, eligibility.PageCount)
				if renderErr != nil && !errors.Is(renderErr, errRenderedPageCount) {
					return r, fmt.Errorf("render OCR PDF: %w", renderErr)
				}
				if renderErr == nil {
					same, compareErr := visionImagesEqual(l.work, key, rendered)
					rendered.Close()
					if compareErr != nil {
						if errors.Is(compareErr, errRenderedVisionRead) {
							return r, compareErr
						}
						if failure := captureProofError(l, compareErr); failure != nil {
							return r, failure
						}
					} else if same {
						r.Vision = captureStatus{Status: "verified", ManifestSHA256: &digest}
					}
				}
			}
		} else if ioErr := captureProofError(l, err); ioErr != nil {
			return r, ioErr
		}
	}
	if !checkOK {
		return r, nil
	}
	_, checkRecipe, err := encodeCheckerRecipe()
	if err != nil {
		return r, err
	}
	checkKey, err := (checkerKey{VisionManifest: digest, Recipe: checkRecipe, Terms: checkTerms}).digest()
	if err != nil {
		return r, err
	}
	r.checkKey = checkKey
	_, exists, err = captureDirectory(l.work, "check", checkKey)
	if err != nil || !exists {
		return r, err
	}
	r.Checker.Status = "invalid"
	_, err = proofCheck(l, key, checkKey, terms)
	if err != nil {
		return r, captureProofError(l, err)
	}
	check, err := readBundle(l.work, "check", checkKey)
	if err != nil {
		_, failure := captureFailure(err, false)
		return r, failure
	}
	if check.Check.TermsID != e.edition.OCR.CheckerTerms || check.Check.TermsSHA256 != checkTerms {
		return r, nil
	}
	checkDigest := hashLine(check.Manifest)
	r.Checker = captureStatus{Status: "verified", ManifestSHA256: &checkDigest}
	return r, nil
}
