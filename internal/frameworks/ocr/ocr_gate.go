package ocr

import (
	"errors"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/registry"
)

type GateDecision = build.OCRGateDecision

func (CaptureService) Gate(root string, reg *registry.Registry, bound map[string]string, waiverBytes []byte, selection int) (map[EditionKey]GateDecision, error) {
	return ocrGateVersion(root, reg, bound, waiverBytes, selection)
}

func OCRGate(root string, reg *registry.Registry, bound map[string]string, waiverBytes []byte) (map[EditionKey]GateDecision, error) {
	return ocrGateVersion(root, reg, bound, waiverBytes, 1)
}

func ocrGateVersion(root string, reg *registry.Registry, bound map[string]string, waiverBytes []byte, version int) (map[EditionKey]GateDecision, error) {
	var waivers *waiverFile
	if waiverBytes != nil {
		var err error
		waivers, err = parseWaivers(waiverBytes, reg)
		if err != nil {
			return nil, fmt.Errorf("parse OCR waivers: %w", err)
		}
	}
	sealed := selectionReader(root, reg, bound)
	checks, err := verifyReplayVersion(root, reg, bound, version)
	if err != nil {
		return nil, err
	}
	data, err := sealed.read("ocr/selection.jsonl", maxSelectionBytes)
	if err != nil {
		return nil, err
	}
	rows, err := decodeSelection(data, version)
	if err != nil {
		return nil, err
	}
	decisions := make(map[EditionKey]GateDecision, len(rows))
	source := sealedBundleSource{root: root, sealed: &sealed}
	for _, row := range rows {
		key := EditionKey{Code: row.Code, Version: row.Version}
		decisions[key] = GateDecision{}
		selected := checks[key]
		if selected == nil {
			continue
		}
		check := selected.check
		if selected.pages != nil {
			decision, e := gateDecision(check, selected.pages, waivers, true)
			if e != nil {
				return nil, fmt.Errorf("validate OCR waiver: %w", e)
			}
			if !decision.Admitted {
				return nil, errors.New("OCR snapshot integrity: selected correction is not admitted")
			}
			decision.Corrected = true
			decisions[key] = decision
			continue
		}
		layout := "vision"
		digest := ""
		if row.Vision.Status == "verified" {
			digest = *row.Vision.ManifestSHA256
		} else {
			layout = "check-input"
			path, e := source.path("check", *row.Checker.ManifestSHA256)
			if e != nil {
				return nil, e
			}
			manifest, e := sealed.readPath(path+"/manifest.json", 1024*1024)
			if e != nil {
				return nil, e
			}
			c, e := decodeCheckManifest(manifest)
			if e != nil {
				return nil, e
			}
			digest = c.VisionManifestSHA256
		}
		path, err := source.path(layout, digest)
		if err != nil {
			return nil, err
		}
		contents, err := readCheckerInputWith(path, layout == "vision", &sealed)
		if err != nil {
			return nil, err
		}
		decision, err := gateDecision(check, contents.Pages, waivers, row.Vision.Status == "verified" && row.Checker.Status == "verified")
		if err != nil {
			return nil, fmt.Errorf("validate OCR waiver: %w", err)
		}
		decisions[key] = decision
	}
	return decisions, nil
}

func gateDecision(check *boundCheck, input []bundlePage, waivers *waiverFile, pair bool) (GateDecision, error) {
	usable, err := checkUsable(check, len(input), waivers)
	if err != nil || !usable || !pair {
		return GateDecision{}, err
	}
	pages := make([]string, len(input))
	for i, page := range input {
		pages[i] = page.Text
	}
	return GateDecision{Admitted: true, Flagged: check.result.Verdict == "flagged", Pages: pages}, nil
}
