package build

import (
	"fmt"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

func verifyCatalogTextSources(frozen *snapshotParseInputs, catalogs []catalog) error {
	selection := steprecipe.OCRSelection(frozen.manifest.Recipe.Version)
	if selection != 2 {
		for _, c := range catalogs {
			if c.TextSource != "" {
				return fmt.Errorf("catalog text source mismatch")
			}
		}
		return nil
	}
	versions := releaseVersions(frozen.registry)
	if len(catalogs) != len(versions) {
		return fmt.Errorf("catalog editions mismatch")
	}
	if frozen.ocr == nil {
		return fmt.Errorf("OCR gate unavailable")
	}
	waivers, err := frozen.read("trachuan/ocr-waivers.yaml", true)
	if err != nil {
		return err
	}
	decisions, err := frozen.ocr.Gate(frozen.dir, frozen.registry, frozen.manifest.Outputs, waivers, selection)
	if err != nil {
		return fmt.Errorf("OCR gate: %w", err)
	}
	for i, v := range versions {
		c := catalogs[i]
		if c.Code != v.Code || c.Version != v.Version {
			return fmt.Errorf("catalog editions mismatch")
		}
		file, err := v.SelectedSourceWithTable(frozen.table)
		if err != nil {
			return hide("select source", err)
		}
		entry, _ := frozen.table.Requirements(v.Parser)
		var decision OCRGateDecision
		if entry.OCRPages {
			var ok bool
			if decision, ok = decisions[OCREditionKey{Code: v.Code, Version: v.Version}]; !ok {
				return fmt.Errorf("OCR gate decision missing")
			}
		}
		if c.TextSource != catalogTextSource(file, entry.OCRPages, decision) {
			return fmt.Errorf("catalog text source mismatch")
		}
		if c.TextSource == "ocr_agent_corrected" {
			return fmt.Errorf("corrected OCR provenance requires frameworks schema 2")
		}
	}
	return nil
}
