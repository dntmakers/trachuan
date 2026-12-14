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
	clock         func() time.Time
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
	checkPath     string
	checkRoot     string
	correction    *captureCorrection
	optIn         bool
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

func captureSelectionState(ctx context.Context, options *captureOptions, l *ledger, preopened bool, reg *registry.Registry, read func(registry.File) ([]byte, error), count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer) ([]captureRow, error) {
	return captureSelectionWith(ctx, options, l, preopened, reg, read, count, layout, renderer, selectionPolicy{version: 1})
}

func captureSelectionWith(ctx context.Context, options *captureOptions, l *ledger, preopened bool, reg *registry.Registry, read func(registry.File) ([]byte, error), count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer, policy selectionPolicy) (result []captureRow, resultErr error) {
	if policy.version != 1 && policy.version != 2 {
		return nil, errors.New("unsupported OCR selection version")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if reg == nil {
		return nil, errors.New("OCR registry missing")
	}
	var editions []registry.Framework
	for _, f := range reg.Frameworks {
		if f.Parser != "" && f.OCR != nil {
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
			clock := options.clock
			if clock == nil {
				clock = time.Now
			}
			l, err = openLedgerState(ctx, options.Managed, options.Work, clock, true)
			if err != nil && !errors.Is(err, errOCRNotInitialized) {
				return nil, fmt.Errorf("open OCR ledger: %w", err)
			}
			opened = true
		}
		e := captureEdition{row: captureRow{SchemaVersion: policy.version, Code: f.Code, Version: f.Version, PDFSHA256: pdfDigest}, edition: f, pdf: pdf}
		row, err := captureEditionSelectionWith(ctx, l, e, reg.OCRProviderTerms, count, layout, renderer, policy)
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
	return captureEditionSelectionWith(ctx, l, e, terms, count, layout, renderer, selectionPolicy{version: 1})
}

func captureEditionSelectionWith(ctx context.Context, l *ledger, e captureEdition, terms map[string]registry.OCRTerms, count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer, policy selectionPolicy) (captureRow, error) {
	r, err := captureVisionCheckSelection(ctx, l, e, terms, count, layout, renderer)
	r.optIn = policy.version == 2 && e.edition.OCR.SchemaVersion == 3
	if err != nil || !r.optIn || r.Vision.Status != "verified" {
		return r, err
	}
	r.correction, err = liveCorrection(l, r.visionKey, *r.Vision.ManifestSHA256, e.edition, terms, policy.waivers)
	return r, err
}

func captureVisionCheckSelection(ctx context.Context, l *ledger, e captureEdition, terms map[string]registry.OCRTerms, count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer) (captureRow, error) {
	r := e.row
	r.Vision.Status, r.Checker.Status = "missing", "missing"
	checkers, err := registryCheckers(e.edition.OCR)
	if err != nil {
		return r, err
	}
	candidates, err := checkerCandidates(checkers, "", terms)
	if err != nil {
		return r, err
	}
	for _, candidate := range candidates {
		if !candidate.valid {
			r.Checker.Status = "invalid"
		}
	}
	visionRow, digest, err := captureVisionSelectionDigest(ctx, l, e, terms, count, layout, renderer)
	visionRow.Checker = r.Checker
	r = visionRow
	if err != nil || digest == "" {
		return r, err
	}
	key := r.visionKey
	candidates, err = checkerCandidates(checkers, digest, terms)
	if err != nil {
		return r, err
	}
	index, status, bound, err := selectLiveChecker(l, key, candidates, terms)
	if err != nil {
		return r, err
	}
	r.Checker.Status = status
	if index < 0 {
		return r, nil
	}
	r.checkKey = candidates[index].selectedKey
	if r.checkKey == "" {
		r.checkKey, err = candidates[index].key.digest()
	}
	if err != nil {
		return r, err
	}
	r.checkPath, err = bundleLocation(l.work, "check", r.checkKey)
	if record := agentCompletion(l, r.checkKey); record != nil {
		r.checkPath, err = agentBundlePath(l, *record)
	}
	if err != nil {
		return r, err
	}
	r.checkRoot = filepath.Join(l.work, "ocr")
	check, err := readBundleDirectory(r.checkPath, "check")
	if err != nil {
		return r, err
	}
	checkDigest := hashLine(check.Manifest)
	if checkDigest != bound.binding.CheckManifestSHA256 {
		return r, errors.New("checker evidence changed during capture")
	}
	r.Checker.ManifestSHA256 = &checkDigest
	return r, nil
}

func captureVisionSelection(ctx context.Context, l *ledger, e captureEdition, terms map[string]registry.OCRTerms, count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer) (captureRow, error) {
	r, _, err := captureVisionSelectionDigest(ctx, l, e, terms, count, layout, renderer)
	return r, err
}

func captureVisionSelectionDigest(ctx context.Context, l *ledger, e captureEdition, terms map[string]registry.OCRTerms, count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer) (captureRow, string, error) {
	r := e.row
	visionTerms, visionOK := captureTerm(terms, e.edition.OCR.VisionTerms, "google-vision")
	r.Vision.Status = "missing"
	if !visionOK {
		r.Vision.Status = "invalid"
	}
	_, recipe, err := encodeVisionRecipeID(e.edition.OCR.VisionRecipe)
	if err != nil {
		return r, "", err
	}
	if l == nil || visionTerms == "" {
		return r, "", nil
	}
	key, err := (visionBundleKey{Code: r.Code, Version: r.Version, PDF: r.PDFSHA256, Recipe: recipe, Terms: visionTerms}).digest()
	if err != nil {
		return r, "", err
	}
	r.visionKey = key
	path, exists, err := captureDirectory(l.work, "vision", key)
	if err != nil || !exists {
		return r, "", err
	}
	r.Vision.Status = "invalid"
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return r, "", err
	}
	data, err := readPrivateAt(dir, "manifest.json", 1024*1024)
	closeErr := dir.Close()
	if closeErr != nil {
		return r, "", closeErr
	}
	if err != nil {
		_, failure := captureFailure(err, false)
		return r, "", failure
	}
	manifest, err := decodeVisionManifest(data)
	if err != nil || manifest.Code != r.Code || manifest.Version != r.Version || manifest.PDFSHA256 != r.PDFSHA256 || manifest.TermsID != e.edition.OCR.VisionTerms || manifest.TermsSHA256 != visionTerms || !visionRecipeMatches(e.edition.OCR.VisionRecipe, manifest.Recipe) {
		return r, "", nil
	}
	digest := hashLine(data)
	if visionOK {
		if err = verifyVisionBundle(l, key, terms); err == nil {
			if count == nil || layout == nil {
				return r, "", errors.New("OCR eligibility runtime missing")
			}
			eligibility, eligibilityErr := CheckEligibility(ctx, e.pdf, count, layout)
			if eligibilityErr != nil {
				return r, "", eligibilityErr
			}
			if eligibility.Eligible && eligibility.PageCount == len(manifest.Images) {
				rendered, renderErr := RenderVisionPages(ctx, renderer, e.pdf, eligibility.PageCount)
				if renderErr != nil && !errors.Is(renderErr, errRenderedPageCount) {
					return r, "", fmt.Errorf("render OCR PDF: %w", renderErr)
				}
				if renderErr == nil {
					same, compareErr := visionImagesEqual(l.work, key, rendered)
					rendered.Close()
					if compareErr != nil {
						if errors.Is(compareErr, errRenderedVisionRead) {
							return r, "", compareErr
						}
						if failure := captureProofError(l, compareErr); failure != nil {
							return r, "", failure
						}
					} else if same {
						r.Vision = captureStatus{Status: "verified", ManifestSHA256: &digest}
					}
				}
			}
		} else if ioErr := captureProofError(l, err); ioErr != nil {
			return r, "", ioErr
		}
	}
	return r, digest, nil
}
