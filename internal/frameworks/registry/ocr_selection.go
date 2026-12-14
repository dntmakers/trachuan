package registry

import (
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
	"gopkg.in/yaml.v3"
)

const (
	VisionRecipeV1      = "vision-ocr/builtin-latest/framework-ocr-vision-1"
	VisionRecipeV2      = "vision-ocr/builtin-latest/framework-ocr-vision-2"
	CurrentVisionRecipe = VisionRecipeV2
)

func VisionRendererVersion(id string) (string, bool) {
	switch id {
	case VisionRecipeV1:
		return "26.11.0", true
	case VisionRecipeV2:
		return "26.12.0", true
	default:
		return "", false
	}
}

type OCRChecker struct {
	CheckerRecipe string `yaml:"checker_recipe"`
	CheckerTerms  string `yaml:"checker_terms"`
}

type OCRCorrection struct {
	Recipe   string       `yaml:"recipe"`
	Terms    string       `yaml:"terms"`
	Checkers []OCRChecker `yaml:"checkers"`
}

type OCR struct {
	SchemaVersion int            `yaml:"schema_version"`
	Source        string         `yaml:"source"`
	VisionRecipe  string         `yaml:"vision_recipe"`
	CheckerRecipe string         `yaml:"checker_recipe"`
	VisionTerms   string         `yaml:"vision_terms"`
	CheckerTerms  string         `yaml:"checker_terms"`
	Checkers      []OCRChecker   `yaml:"checkers"`
	Correction    *OCRCorrection `yaml:"correction,omitempty"`
}

func (o OCR) MarshalYAML() (any, error) {
	if o.SchemaVersion != 1 && o.SchemaVersion != 2 && o.SchemaVersion != 3 {
		return nil, fmt.Errorf("invalid OCR schema version")
	}
	value := struct {
		SchemaVersion int            `yaml:"schema_version"`
		Source        string         `yaml:"source"`
		VisionRecipe  string         `yaml:"vision_recipe"`
		CheckerRecipe string         `yaml:"checker_recipe,omitempty"`
		VisionTerms   string         `yaml:"vision_terms"`
		CheckerTerms  string         `yaml:"checker_terms,omitempty"`
		Checkers      []OCRChecker   `yaml:"checkers,omitempty"`
		Correction    *OCRCorrection `yaml:"correction,omitempty"`
	}{SchemaVersion: o.SchemaVersion, Source: o.Source, VisionRecipe: o.VisionRecipe, VisionTerms: o.VisionTerms}
	if o.SchemaVersion == 1 {
		value.CheckerRecipe, value.CheckerTerms = o.CheckerRecipe, o.CheckerTerms
	} else {
		value.Checkers = o.Checkers
		if o.SchemaVersion == 3 {
			value.Correction = o.Correction
		}
	}
	return value, nil
}

func validateOCRNodes(root *yaml.Node) error {
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	top := root.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value != "frameworks" || top.Content[i+1].Kind != yaml.SequenceNode {
			continue
		}
		for _, f := range top.Content[i+1].Content {
			if f.Kind != yaml.MappingNode {
				continue
			}
			for j := 0; j+1 < len(f.Content); j += 2 {
				if f.Content[j].Value != "ocr" {
					continue
				}
				mapping := f.Content[j+1]
				if mapping.Kind != yaml.MappingNode {
					return fmt.Errorf("ocr must be a mapping")
				}
				keys := map[string]bool{}
				for k := 0; k+1 < len(mapping.Content); k += 2 {
					keys[mapping.Content[k].Value] = true
				}
				if keys["checkers"] && (keys["checker_recipe"] || keys["checker_terms"]) {
					return fmt.Errorf("mixed OCR checker shapes")
				}
				for k := 0; k+1 < len(mapping.Content); k += 2 {
					key, value := mapping.Content[k], mapping.Content[k+1]
					if key.Value == "correction" {
						if err := validateCorrectionNode(value); err != nil {
							return err
						}
						continue
					}
					if key.Value == "checkers" {
						if value.Kind != yaml.SequenceNode {
							return fmt.Errorf("invalid OCR checkers")
						}
						for _, item := range value.Content {
							if item.Kind != yaml.MappingNode || len(item.Content) != 4 {
								return fmt.Errorf("invalid OCR checker")
							}
							for n := 0; n < len(item.Content); n += 2 {
								if item.Content[n].Tag != "!!str" || item.Content[n+1].Kind != yaml.ScalarNode || item.Content[n+1].Tag != "!!str" {
									return fmt.Errorf("invalid OCR checker field")
								}
							}
						}
						continue
					}
					tag := "!!str"
					if key.Value == "schema_version" {
						tag = "!!int"
					}
					if key.Tag != "!!str" || value.Kind != yaml.ScalarNode || value.Tag != tag {
						return fmt.Errorf("invalid OCR field type")
					}
				}
			}
		}
	}
	return nil
}

func (f Framework) SelectedOCRSource() (File, error) {
	return f.selectedOCRSource(nil)
}

func (f Framework) selectedOCRSource(table parse.Table) (File, error) {
	if err := f.validateCISBinding(table); err != nil {
		return File{}, err
	}
	if f.Parser != "" {
		entry, ok := table.Requirements(f.Parser)
		if ok && !entry.OCRPages {
			return File{}, fmt.Errorf("parser does not support OCR pages")
		}
	}
	if f.OCR == nil || f.OCR.Source == "" {
		return File{}, fmt.Errorf("OCR source not registered as PDF")
	}
	var selected File
	count := 0
	for _, file := range f.Files {
		if file.Path == f.OCR.Source {
			selected = file
			count++
		}
	}
	if count != 1 || selected.Format != "pdf" || (selected.Role != "text" && (f.Parser != "" || selected.Role != "guide")) {
		return File{}, fmt.Errorf("OCR source not registered as PDF")
	}
	return selected, nil
}

func (f Framework) validateOCR(table parse.Table) error {
	if err := f.validateCISBinding(table); err != nil {
		return err
	}
	entry, known := table.Requirements(f.Parser)
	if f.Parser != "" && !known {
		return fmt.Errorf("unknown or invalid parser")
	}
	if f.Parser != "" && entry.OCRPages != (f.OCR != nil) {
		return fmt.Errorf("parser OCR capability mismatch")
	}
	if f.OCR == nil {
		return nil
	}
	o := f.OCR
	_, knownVision := VisionRendererVersion(o.VisionRecipe)
	if !knownVision || !codePattern.MatchString(o.VisionTerms) {
		return fmt.Errorf("invalid OCR configuration")
	}
	switch o.SchemaVersion {
	case 1:
		if o.Correction != nil {
			return fmt.Errorf("invalid OCR correction")
		}
		if o.CheckerRecipe != "claude-opus-5-5/high/framework-ocr-check-1" || !codePattern.MatchString(o.CheckerTerms) || (len(o.Checkers) != 0 && (len(o.Checkers) != 1 || o.Checkers[0] != (OCRChecker{o.CheckerRecipe, o.CheckerTerms}))) {
			return fmt.Errorf("invalid OCR configuration")
		}
		o.Checkers = []OCRChecker{{o.CheckerRecipe, o.CheckerTerms}}
	case 2, 3:
		if o.SchemaVersion == 2 && o.Correction != nil || o.SchemaVersion == 3 && !validCorrection(o.Correction) {
			return fmt.Errorf("invalid OCR correction")
		}
		if o.CheckerRecipe != "" || o.CheckerTerms != "" || len(o.Checkers) < 1 || len(o.Checkers) > 3 {
			return fmt.Errorf("invalid OCR configuration")
		}
		seen := map[string]bool{}
		for _, checker := range o.Checkers {
			provider := ""
			switch {
			case checker.CheckerRecipe == "claude-opus-5-5/high/framework-ocr-check-1" && checker.CheckerTerms == "claude-commercial-2026-11-28":
				provider = "claude"
			case checker.CheckerRecipe == "gpt-6-astra/high/framework-ocr-check-2" && checker.CheckerTerms == "openai-api-standard-2026-11-29":
				provider = "openai"
			case checker.CheckerRecipe == "agent-sol/framework-ocr-check-agent-1" && checker.CheckerTerms == "coding-agents-2026-11-30":
				provider = "coding-agents"
			default:
				return fmt.Errorf("invalid OCR checker")
			}
			if seen[provider] {
				return fmt.Errorf("duplicate OCR checker provider")
			}
			seen[provider] = true
		}
	default:
		return fmt.Errorf("invalid OCR configuration")
	}
	if f.Parser != "" && (!known || !entry.OCRPages || f.ParseSource != o.Source) {
		return fmt.Errorf("invalid OCR parser or source")
	}
	_, err := f.selectedOCRSource(table)
	return err
}

func validCorrection(c *OCRCorrection) bool {
	return c != nil && c.Recipe == "agent-sol/framework-ocr-correct-1" && c.Terms == "coding-agents-2026-12-01" && len(c.Checkers) == 1 && c.Checkers[0] == (OCRChecker{"agent-sol/framework-ocr-check-corrected-1", "coding-agents-2026-12-01"})
}

func validateCorrectionNode(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("invalid OCR correction")
	}
	fields := map[string]bool{"recipe": false, "terms": false, "checkers": false}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.Tag != "!!str" {
			return fmt.Errorf("invalid OCR correction field")
		}
		if seen, ok := fields[key.Value]; !ok || seen {
			return fmt.Errorf("invalid OCR correction field")
		}
		fields[key.Value] = true
		if key.Value == "checkers" {
			if value.Kind != yaml.SequenceNode {
				return fmt.Errorf("invalid OCR correction checkers")
			}
			for _, item := range value.Content {
				if item.Kind != yaml.MappingNode || len(item.Content) != 4 {
					return fmt.Errorf("invalid OCR checker")
				}
				for n := 0; n < len(item.Content); n += 2 {
					if item.Content[n].Tag != "!!str" || item.Content[n+1].Kind != yaml.ScalarNode || item.Content[n+1].Tag != "!!str" {
						return fmt.Errorf("invalid OCR checker field")
					}
				}
			}
		} else if value.Kind != yaml.ScalarNode || value.Tag != "!!str" {
			return fmt.Errorf("invalid OCR correction value")
		}
	}
	for _, present := range fields {
		if !present {
			return fmt.Errorf("missing OCR correction field")
		}
	}
	return nil
}
