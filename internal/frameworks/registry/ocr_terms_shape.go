package registry

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

func validateTermsShape(root *yaml.Node) error {
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	top := root.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value != "ocr_provider_terms" {
			continue
		}
		terms := top.Content[i+1]
		if terms.Kind != yaml.MappingNode {
			return fmt.Errorf("OCR terms must be a mapping")
		}
		for j := 0; j+1 < len(terms.Content); j += 2 {
			if terms.Content[j].Tag != "!!str" || !codePattern.MatchString(terms.Content[j].Value) {
				return fmt.Errorf("invalid OCR terms ID")
			}
			if err := validateTermsRecordShape(terms.Content[j+1]); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateTermsRecordShape(record *yaml.Node) error {
	fields := map[string]bool{"provider": false, "operations": false, "account_profile": false, "payload": false, "training_use": false, "retention": false, "exceptions": false, "terms_urls": false, "read_on": false, "approved_on": false, "review_until": false}
	if record.Kind != yaml.MappingNode {
		return fmt.Errorf("OCR terms record must be a mapping")
	}
	for i := 0; i+1 < len(record.Content); i += 2 {
		key, value := record.Content[i], record.Content[i+1]
		if _, ok := fields[key.Value]; !ok || key.Tag != "!!str" || fields[key.Value] {
			return fmt.Errorf("invalid OCR terms field")
		}
		fields[key.Value] = true
		switch key.Value {
		case "operations", "terms_urls":
			if value.Kind != yaml.SequenceNode {
				return fmt.Errorf("invalid OCR terms list")
			}
			for _, item := range value.Content {
				if key.Value == "terms_urls" {
					if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
						return fmt.Errorf("invalid OCR terms URL")
					}
				} else if err := validateOperationShape(item); err != nil {
					return err
				}
			}
		default:
			if value.Kind != yaml.ScalarNode || (value.Tag != "!!str" && value.Tag != "!!timestamp") {
				return fmt.Errorf("invalid OCR terms value")
			}
		}
	}
	for _, present := range fields {
		if !present {
			return fmt.Errorf("missing OCR terms field")
		}
	}
	return nil
}

func validateOperationShape(node *yaml.Node) error {
	fields := map[string]bool{"origin": false, "method": false, "path": false}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("invalid OCR operation")
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if _, ok := fields[key.Value]; !ok || key.Tag != "!!str" || fields[key.Value] || value.Kind != yaml.ScalarNode || value.Tag != "!!str" {
			return fmt.Errorf("invalid OCR operation field")
		}
		fields[key.Value] = true
	}
	for _, present := range fields {
		if !present {
			return fmt.Errorf("missing OCR operation field")
		}
	}
	return nil
}
