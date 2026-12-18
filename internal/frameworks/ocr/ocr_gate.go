package ocr

import (
	"errors"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/registry"
)

type GateDecision = build.OCRGateDecision

func (CaptureService) Gate(root string, reg *registry.Registry, bound map[string]string, waiverBytes, approvalBytes []byte, selection int) (map[EditionKey]GateDecision, error) {
	var policy parserInputPolicy
	var err error
	switch {
	case selection == 1 && approvalBytes == nil:
		policy.legacy = true
	case selection == 2:
		policy, err = approvalPolicy(reg, approvalBytes)
	default:
		err = errors.New("unsupported OCR parser input version")
	}
	if err != nil {
		return nil, err
	}
	decisions, err := ocrGateVersion(root, reg, bound, waiverBytes, selection)
	if err != nil {
		return nil, err
	}
	return parserInputs(policy, reg, decisions)
}

func OCRGate(root string, reg *registry.Registry, bound map[string]string, waiverBytes []byte) (map[EditionKey]GateDecision, error) {
	return CaptureService{}.Gate(root, reg, bound, waiverBytes, nil, 1)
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
	return ocrGateParsed(root, reg, bound, waivers, version, false)
}

func optInEditions(reg *registry.Registry, version int) map[EditionKey]bool {
	optIn := make(map[EditionKey]bool)
	if reg == nil || version != 2 {
		return optIn
	}
	for _, f := range reg.Frameworks {
		if f.Parser != "" && f.OCR != nil && f.OCR.SchemaVersion == 3 {
			optIn[EditionKey{Code: f.Code, Version: f.Version}] = true
		}
	}
	return optIn
}

func ocrGateParsed(root string, reg *registry.Registry, bound map[string]string, waivers *waiverFile, version int, optInOnly bool) (map[EditionKey]GateDecision, error) {
	optIn := optInEditions(reg, version)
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
		if selected == nil || (optInOnly && !optIn[key]) {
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
			decision.Corrected, decision.PagesSHA256 = true, selected.pagesSHA256
			decisions[key] = decision
			continue
		}
		pair := row.Vision.Status == "verified" && row.Checker.Status == "verified"
		if optIn[key] && !pair {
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
			manifest, e := sealed.readPath(path+"/manifest.json", maxBundleManifestBytes)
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
		decision, err := fallbackDecision(check, contents.Pages, waivers, pair, optIn[key])
		if err != nil {
			return nil, fmt.Errorf("validate OCR waiver: %w", err)
		}
		if decision.Admitted {
			decision.PagesSHA256 = contents.Vision.Pages.SHA256
		}
		decisions[key] = decision
	}
	return decisions, nil
}

func fallbackDecision(check *boundCheck, input []bundlePage, waivers *waiverFile, pair, optIn bool) (GateDecision, error) {
	if optIn && (!pair || check == nil || check.result == nil || !checkComplete(check.result, len(input))) {
		return GateDecision{}, nil
	}
	return gateDecision(check, input, waivers, pair)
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
