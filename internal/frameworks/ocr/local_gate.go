package ocr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func (s CaptureService) LocalGate(ctx context.Context, cfg build.Config, reg *registry.Registry, count func(context.Context, []byte) (int, error), extractor build.PDFExtractor) (map[EditionKey]GateDecision, error) {
	prepared, err := build.PrepareConfig(cfg)
	if err != nil {
		return nil, err
	}
	source, work := prepared.SourceDir, prepared.WorkDir
	home, err := accountHome()
	if err != nil {
		return nil, err
	}
	waiver, err := readLocalWaivers(source)
	if err != nil {
		return nil, err
	}
	approvals, err := readLocalApprovals(source)
	if err != nil {
		return nil, err
	}
	policy, err := approvalPolicy(reg, approvals)
	if err != nil {
		return nil, err
	}
	managed := filepath.Join(home, "Library", "Application Support", "trachuan", "frameworks-ocr")
	read := func(file registry.File) ([]byte, error) { return reg.ReadAt(source, file.Path, reg.ParserTable) }
	layout := func(ctx context.Context, data []byte) ([]string, error) {
		if extractor == nil {
			return nil, errors.New("OCR eligibility runtime missing")
		}
		input, e := extractor.Extract(ctx, data, true, false)
		return input.Layout, e
	}
	return localPolicyGate(ctx, policy, managed, work, reg, waiver, read, count, layout, s.Renderer, nil)
}

func localPolicyGate(ctx context.Context, policy parserInputPolicy, managed, work string, reg *registry.Registry, waiverBytes []byte, read func(registry.File) ([]byte, error), count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer, clock func() time.Time) (map[EditionKey]GateDecision, error) {
	decisions, err := localGateParsed(ctx, managed, work, reg, waiverBytes, read, count, layout, renderer, clock)
	if err != nil {
		return nil, err
	}
	return parserInputs(policy, reg, decisions)
}

func readLocalWaivers(source string) ([]byte, error) {
	return readLocalPrivate(source, "trachuan/ocr-waivers.yaml", build.ReadOCRWaiver)
}

func readLocalApprovals(source string) ([]byte, error) {
	return readLocalPrivate(source, "trachuan/ocr-approvals.yaml", build.ReadOCRApprovals)
}

func readLocalPrivate(source, path string, readFile func(*os.Root, string) ([]byte, error)) ([]byte, error) {
	source, err := filepath.EvalSymlinks(source)
	if err != nil {
		return nil, err
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return nil, err
	}
	name, err := build.CheckedSourceFile(source, path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	data, err := readFile(root, name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func localGateParsed(ctx context.Context, managed, work string, reg *registry.Registry, waiverBytes []byte, read func(registry.File) ([]byte, error), count func(context.Context, []byte) (int, error), layout func(context.Context, []byte) ([]string, error), renderer VisionRenderer, clock func() time.Time) (decisions map[EditionKey]GateDecision, resultErr error) {
	var waivers *waiverFile
	if waiverBytes != nil {
		var err error
		waivers, err = parseWaivers(waiverBytes, reg)
		if err != nil {
			return nil, fmt.Errorf("parse OCR waivers: %w", err)
		}
	}
	if clock == nil {
		clock = time.Now
	}
	l, err := openLedgerState(ctx, managed, work, clock, true)
	if err != nil && !errors.Is(err, errOCRNotInitialized) {
		return nil, fmt.Errorf("open OCR ledger: %w", err)
	}
	if l != nil {
		defer func() {
			if e := l.Close(); e != nil {
				decisions = nil
				resultErr = errors.Join(resultErr, e)
			}
		}()
	}
	rows, err := captureSelectionWith(ctx, nil, l, true, reg, read, count, layout, renderer, selectionPolicy{version: 2, waivers: waivers})
	if err != nil {
		return nil, err
	}
	decisions = make(map[EditionKey]GateDecision, len(rows))
	for _, row := range rows {
		reading, e := localGateRow(l, work, reg, row, waivers)
		if e != nil {
			return nil, e
		}
		decisions[EditionKey{Code: row.Code, Version: row.Version}] = reading.decision
	}
	return decisions, nil
}

type gateReading struct {
	decision    GateDecision
	reading     *string
	check       *string
	verdict     *string
	images      []fileReference
	pagesSHA256 string
}

func localGateRow(l *ledger, work string, reg *registry.Registry, row captureRow, waivers *waiverFile) (gateReading, error) {
	var g gateReading
	if row.Vision.Status == "verified" {
		g.reading = row.Vision.ManifestSHA256
	}
	if row.correction != nil {
		c := row.correction.choice
		verdict := "clean"
		if c.decision.Flagged {
			verdict = "flagged"
		}
		g.decision, g.reading, g.check, g.verdict = c.decision, &c.manifestSHA256, &c.checkManifestSHA256, &verdict
		return g, nil
	}
	if row.Checker.Status != "verified" {
		return g, nil
	}
	check, err := proofCheck(l, row.visionKey, row.checkKey, reg.OCRProviderTerms)
	if err != nil {
		return g, err
	}
	contents, err := readCheckerInput(filepath.Join(work, "ocr", "vision", row.visionKey), true)
	if err != nil {
		return g, err
	}
	checkBundle, err := readBundleDirectory(row.checkPath, "check")
	if err != nil {
		return g, err
	}
	if hashLine(contents.Manifest) != checkBundle.Check.VisionManifestSHA256 || hashLine(checkBundle.Manifest) != *row.Checker.ManifestSHA256 || (row.Vision.Status == "verified" && hashLine(contents.Manifest) != *row.Vision.ManifestSHA256) || check.binding.CheckManifestSHA256 != *row.Checker.ManifestSHA256 {
		return g, errors.New("OCR evidence changed during gate")
	}
	g.check = row.Checker.ManifestSHA256
	if check.result != nil {
		verdict := check.result.Verdict
		g.verdict = &verdict
	}
	g.decision, err = fallbackDecision(check, contents.Pages, waivers, row.Vision.Status == "verified", row.optIn)
	if err != nil {
		return g, fmt.Errorf("validate OCR waiver: %w", err)
	}
	if g.decision.Admitted {
		g.decision.PagesSHA256 = contents.Vision.Pages.SHA256
	}
	g.images, g.pagesSHA256 = contents.Vision.Images, contents.Vision.Pages.SHA256
	return g, nil
}
