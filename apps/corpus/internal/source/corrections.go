package source

import (
	"fmt"
	"io"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Correction struct {
	Key      string             `yaml:"key"`
	Number   string             `yaml:"number"`
	Set      CorrectionSet      `yaml:"set"`
	Eligible *bool              `yaml:"eligible"`
	Hold     bool               `yaml:"hold"`
	Reason   string             `yaml:"reason"`
	Evidence CorrectionEvidence `yaml:"evidence"`
	Reviewed string             `yaml:"reviewed"`
}

type CorrectionSet struct {
	StatusClass *string `yaml:"status_class"`
	EffFrom     *string `yaml:"eff_from"`
	EffTo       *string `yaml:"eff_to"`
}

type CorrectionEvidence struct {
	Key      string                    `yaml:"key"`
	Anchor   string                    `yaml:"anchor"`
	URL      string                    `yaml:"url"`
	Quote    string                    `yaml:"quote"`
	Sequence []CorrectionEvidenceGroup `yaml:"-"`
}

func (e *CorrectionEvidence) UnmarshalYAML(node *yaml.Node) error {
	var result CorrectionEvidence
	switch node.Kind {
	case yaml.MappingNode:
		var mapping correctionEvidenceMapping
		if err := node.Decode(&mapping); err != nil {
			return fmt.Errorf("decode correction evidence mapping: %w", err)
		}
		result.Key, result.Anchor, result.URL, result.Quote = mapping.Key, mapping.Anchor, mapping.URL, mapping.Quote
	case yaml.SequenceNode:
		if err := node.Decode(&result.Sequence); err != nil {
			return fmt.Errorf("decode correction evidence sequence: %w", err)
		}
	default:
		return fmt.Errorf("correction evidence must be a mapping or sequence")
	}
	*e = result
	return nil
}

func ParseCorrections(data []byte) ([]Correction, error) {
	entries, err := DecodeCorrections(data)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		for _, value := range []*string{entry.Set.EffFrom, entry.Set.EffTo} {
			if value != nil {
				if _, dateErr := time.Parse("2006-01-02", *value); dateErr != nil {
					return nil, fmt.Errorf("parse correction date: %w", dateErr)
				}
			}
		}
		if _, normalizeErr := NormalizeCorrectionEvidence(entry); normalizeErr != nil {
			return nil, fmt.Errorf("normalize correction evidence: %w", normalizeErr)
		}
	}
	return entries, nil
}

const (
	maxCorrectionBytes = 8 << 20
	maxCorrectionRows  = 20000
	maxEvidenceGroups  = 5
	maxEvidenceQuote   = 4096
)

func DecodeCorrections(data []byte) ([]Correction, error) {
	if len(data) > maxCorrectionBytes {
		return nil, fmt.Errorf("corrections exceed %d bytes", maxCorrectionBytes)
	}
	if strings.TrimSpace(string(data)) == "" {
		data = []byte("[]")
	}
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("parse corrections: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("parse trailing corrections: %w", err)
		}
		return nil, fmt.Errorf("multiple correction documents")
	}
	if len(document.Content) != 1 {
		return nil, fmt.Errorf("empty corrections document")
	}
	root := document.Content[0]
	if err := validateCorrectionGraph(root); err != nil {
		return nil, err
	}
	if root.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("corrections must be a sequence")
	}
	if len(root.Content) > maxCorrectionRows {
		return nil, fmt.Errorf("corrections exceed %d entries", maxCorrectionRows)
	}
	if err := validateCorrectionFields(root); err != nil {
		return nil, err
	}
	var entries []Correction
	if err := root.Decode(&entries); err != nil {
		return nil, fmt.Errorf("decode corrections: %w", err)
	}
	return entries, nil
}

func validateCorrectionGraph(root *yaml.Node) error {
	pending := []*yaml.Node{root}
	for len(pending) > 0 {
		last := len(pending) - 1
		node := pending[last]
		pending = pending[:last]
		if node.Kind == yaml.AliasNode || node.Anchor != "" {
			return fmt.Errorf("corrections cannot contain aliases or anchors")
		}
		if node.Tag == "!!null" {
			return fmt.Errorf("corrections cannot contain null values")
		}
		if node.Style&yaml.TaggedStyle != 0 {
			return fmt.Errorf("corrections cannot contain explicit YAML tags")
		}
		switch node.Tag {
		case "!!str", "!!int", "!!bool", "!!seq", "!!map", "!!timestamp":
		default:
			return fmt.Errorf("corrections contain unsupported YAML type %q", node.Tag)
		}
		if node.Kind == yaml.MappingNode {
			seen := make(map[string]bool, len(node.Content)/2)
			for i := 0; i < len(node.Content); i += 2 {
				key := node.Content[i]
				if key.Kind != yaml.ScalarNode || key.Value == "<<" || key.Tag == "!!merge" {
					return fmt.Errorf("corrections mapping keys must be plain scalar fields")
				}
				if seen[key.Value] {
					return fmt.Errorf("duplicate corrections field %q", key.Value)
				}
				seen[key.Value] = true
			}
		}
		pending = append(pending, node.Content...)
	}
	return nil
}

func validateCorrectionFields(root *yaml.Node) error {
	for _, entry := range root.Content {
		if entry.Kind != yaml.MappingNode {
			return fmt.Errorf("correction entry must be a mapping")
		}
		if err := validateAllowedFields(entry, "key", "number", "set", "eligible", "hold", "reason", "evidence", "reviewed"); err != nil {
			return err
		}
		for i := 0; i < len(entry.Content); i += 2 {
			field, value := entry.Content[i].Value, entry.Content[i+1]
			switch field {
			case "set":
				if value.Kind != yaml.MappingNode {
					return fmt.Errorf("correction set must be a mapping")
				}
				if err := validateAllowedFields(value, "status_class", "eff_from", "eff_to"); err != nil {
					return err
				}
			case "evidence":
				if value.Kind == yaml.MappingNode {
					if err := validateAllowedFields(value, "key", "anchor", "url", "quote"); err != nil {
						return err
					}
					if err := validateQuoteNode(value); err != nil {
						return err
					}
				} else if value.Kind == yaml.SequenceNode {
					if len(value.Content) > maxEvidenceGroups {
						return fmt.Errorf("evidence exceeds %d groups", maxEvidenceGroups)
					}
					for _, group := range value.Content {
						if group.Kind != yaml.MappingNode {
							return fmt.Errorf("evidence group must be a mapping")
						}
						if err := validateAllowedFields(group, "fields", "key", "anchor", "url", "quote"); err != nil {
							return err
						}
						if err := validateQuoteNode(group); err != nil {
							return err
						}
					}
				} else {
					return fmt.Errorf("correction evidence must be a mapping or sequence")
				}
			}
		}
	}
	return nil
}

func validateAllowedFields(node *yaml.Node, allowed ...string) error {
	fields := make(map[string]bool, len(allowed))
	for _, field := range allowed {
		fields[field] = true
	}
	for i := 0; i < len(node.Content); i += 2 {
		field := node.Content[i].Value
		if !fields[field] {
			return fmt.Errorf("unknown correction field %q", field)
		}
	}
	return nil
}

func validateQuoteNode(node *yaml.Node) error {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == "quote" && node.Content[i+1].Kind == yaml.ScalarNode && len([]byte(node.Content[i+1].Value)) > maxEvidenceQuote {
			return fmt.Errorf("evidence quote exceeds %d bytes", maxEvidenceQuote)
		}
	}
	return nil
}
