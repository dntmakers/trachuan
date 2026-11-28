package registry

import (
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
	"gopkg.in/yaml.v3"
)

type OCR struct {
	SchemaVersion int    `yaml:"schema_version"`
	Source        string `yaml:"source"`
	VisionRecipe  string `yaml:"vision_recipe"`
	CheckerRecipe string `yaml:"checker_recipe"`
	VisionTerms   string `yaml:"vision_terms"`
	CheckerTerms  string `yaml:"checker_terms"`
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
				for k := 0; k+1 < len(mapping.Content); k += 2 {
					key, value := mapping.Content[k], mapping.Content[k+1]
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

func (f Framework) validateOCR(table parse.Table) error {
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
	if o.SchemaVersion != 1 || o.VisionRecipe != "vision-ocr/builtin-latest/framework-ocr-vision-1" || o.CheckerRecipe != "claude-opus-5-5/high/framework-ocr-check-1" || !codePattern.MatchString(o.VisionTerms) || !codePattern.MatchString(o.CheckerTerms) {
		return fmt.Errorf("invalid OCR configuration")
	}
	if f.Parser != "" && (!known || !entry.OCRPages || f.ParseSource != o.Source) {
		return fmt.Errorf("invalid OCR parser or source")
	}
	for _, file := range f.Files {
		if file.Path == o.Source && file.Format == "pdf" && (file.Role == "text" || (f.Parser == "" && file.Role == "guide")) {
			return nil
		}
	}
	return fmt.Errorf("OCR source not registered as PDF")
}
