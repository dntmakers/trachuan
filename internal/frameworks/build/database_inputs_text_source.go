package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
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
	needsOCR := false
	for _, v := range versions {
		if entry, _ := frozen.table.Requirements(v.Parser); entry.OCRPages {
			needsOCR = true
			break
		}
	}
	var decisions map[OCREditionKey]OCRGateDecision
	if needsOCR || frozen.ocr != nil {
		if frozen.ocr == nil {
			return fmt.Errorf("OCR gate unavailable")
		}
		waivers, err := frozen.read("trachuan/ocr-waivers.yaml", true)
		if err != nil {
			return err
		}
		approvals, err := frozen.read(ocrApprovalsInput, true)
		if err != nil {
			return err
		}
		decisions, err = frozen.ocr.Gate(frozen.dir, frozen.registry, frozen.manifest.Outputs, waivers, approvals, selection)
		if err != nil {
			return fmt.Errorf("OCR gate: %w", err)
		}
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
	}
	return nil
}

func catalogTextSources(catalogs []catalog) map[string]string {
	sources := map[string]string{}
	for _, c := range catalogs {
		if c.TextSource != "" {
			sources[versionKey(c.Code, c.Version)] = c.TextSource
		}
	}
	return sources
}

func schemaVersionFor(textSources map[string]string) int {
	for _, source := range textSources {
		if source == "ocr_agent_corrected" {
			return 2
		}
	}
	return schema.SchemaVersion
}

func (s *snapshotParseInputs) catalogProvenance(base string) (map[string]string, error) {
	if s.textSources != nil {
		return s.textSources, nil
	}
	raw, err := s.artifactState().read(base, "parse", "catalogs.jsonl")
	if err != nil {
		return nil, err
	}
	catalogs, err := decodeCatalogs(raw, steprecipe.OCRSelection(s.manifest.Recipe.Version))
	if err != nil {
		return nil, err
	}
	if err = verifyCatalogTextSources(s, catalogs); err != nil {
		return nil, err
	}
	s.textSources = catalogTextSources(catalogs)
	return s.textSources, nil
}

func (s *snapshotParseInputs) buildSchemaVersion(base string) (int, error) {
	sources, err := s.catalogProvenance(base)
	if err != nil {
		return 0, err
	}
	return schemaVersionFor(sources), nil
}

func decodeCatalogs(raw []byte, selection int) ([]catalog, error) {
	if selection == 2 && len(raw) > 0 {
		for _, line := range bytes.Split(bytes.TrimSuffix(raw, []byte{'\n'}), []byte{'\n'}) {
			keys, err := objectKeys(line)
			if err != nil || !slices.Equal(keys, []string{"code", "version", "text_source", "nodes"}) {
				return nil, fmt.Errorf("invalid catalog line")
			}
		}
	}
	return decodeRows[catalog](raw)
}

func objectKeys(line []byte) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return nil, fmt.Errorf("invalid JSON object")
	}
	var keys []string
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return nil, fmt.Errorf("invalid JSON object")
		}
		var value json.RawMessage
		if err = dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("invalid JSON object")
		}
		keys = append(keys, key)
	}
	if token, err := dec.Token(); err != nil || token != json.Delim('}') {
		return nil, fmt.Errorf("invalid JSON object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("invalid JSON object")
	}
	return keys, nil
}
