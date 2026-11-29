package registry

import (
	"errors"
	"gopkg.in/yaml.v3"
)

func validateOCRCapNodes(root *yaml.Node) error {
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	top := root.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value != "ocr_caps" {
			continue
		}
		caps := top.Content[i+1]
		if caps.Kind != yaml.SequenceNode {
			return errors.New("invalid OCR caps")
		}
		for _, cap := range caps.Content {
			if cap.Kind != yaml.MappingNode {
				return errors.New("invalid OCR cap")
			}
			count := 0
			for j := 0; j+1 < len(cap.Content); j += 2 {
				if cap.Content[j].Value == "checker_usd" || cap.Content[j].Value == "claude_usd" {
					count++
					if cap.Content[j+1].Kind != yaml.ScalarNode || cap.Content[j+1].Tag != "!!str" {
						return errors.New("invalid OCR dollar cap")
					}
				}
			}
			if count != 1 {
				return errors.New("invalid OCR dollar cap")
			}
		}
	}
	return nil
}
