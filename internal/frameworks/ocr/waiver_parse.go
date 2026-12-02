package ocr

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/registry"
	"gopkg.in/yaml.v3"
)

type waiverBinding struct {
	Code                string
	Version             string
	PDFSHA256           string
	CheckManifestSHA256 string
}
type waiverFinding struct {
	FindingSHA256 string `yaml:"finding_sha256"`
	PageReading   string `yaml:"page_reading"`
	Rationale     string `yaml:"rationale"`
}
type waiverEdition struct {
	Code                string          `yaml:"code"`
	Version             string          `yaml:"version"`
	PDFSHA256           string          `yaml:"pdf_sha256"`
	CheckManifestSHA256 string          `yaml:"check_manifest_sha256"`
	Findings            []waiverFinding `yaml:"findings"`
}
type waiverFile struct {
	SchemaVersion int             `yaml:"schema_version"`
	Waivers       []waiverEdition `yaml:"waivers"`
}

func waiverMapping(n *yaml.Node, fields map[string]string) error {
	if n.Kind != yaml.MappingNode || len(n.Content) != len(fields)*2 {
		return errors.New("invalid waiver mapping")
	}
	seen := map[string]bool{}
	for i := 0; i < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		tag, ok := fields[k.Value]
		if k.Kind != yaml.ScalarNode || k.Tag != "!!str" || !ok || seen[k.Value] || v.Tag != tag {
			return errors.New("invalid waiver field")
		}
		seen[k.Value] = true
	}
	return nil
}
func waiverField(n *yaml.Node, name string) *yaml.Node {
	for i := 0; i < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return n.Content[i+1]
		}
	}
	return nil
}
func parseWaivers(data []byte, reg *registry.Registry) (*waiverFile, error) {
	var result waiverFile
	err := decodeClosedYAML(data, build.MaxOCRWaiverBytes, "waiver", &result, func(root *yaml.Node) error {
		if err := waiverMapping(root, map[string]string{"schema_version": "!!int", "waivers": "!!seq"}); err != nil {
			return err
		}
		for _, edition := range waiverField(root, "waivers").Content {
			if err := waiverMapping(edition, map[string]string{"code": "!!str", "version": "!!str", "pdf_sha256": "!!str", "check_manifest_sha256": "!!str", "findings": "!!seq"}); err != nil {
				return err
			}
			for _, finding := range waiverField(edition, "findings").Content {
				if err := waiverMapping(finding, map[string]string{"finding_sha256": "!!str", "page_reading": "!!str", "rationale": "!!str"}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if result.SchemaVersion != 1 || reg == nil {
		return nil, errors.New("invalid waiver version or registry")
	}
	keys := make([]EditionKey, len(result.Waivers))
	for i, w := range result.Waivers {
		if !validHex(w.PDFSHA256, 64) || !validHex(w.CheckManifestSHA256, 64) {
			return nil, errors.New("invalid waiver edition")
		}
		keys[i] = EditionKey{Code: w.Code, Version: w.Version}
	}
	if !registeredUnique(reg, keys) {
		return nil, errors.New("invalid waiver edition")
	}
	return &result, nil
}

func decodeClosedYAML(data []byte, limit int, kind string, out any, shape func(*yaml.Node) error) error {
	if len(data) > limit {
		return fmt.Errorf("OCR %s file too large", kind)
	}
	node, err := registry.SafeYAML(data)
	if err != nil {
		return err
	}
	if len(node.Content) != 1 {
		return fmt.Errorf("invalid %s document", kind)
	}
	if err = shape(node.Content[0]); err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err = dec.Decode(out); err != nil {
		return fmt.Errorf("decode %ss: %w", kind, err)
	}
	var extra any
	if err = dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("multiple or invalid %s documents", kind)
	}
	return nil
}

func registeredUnique(reg *registry.Registry, keys []EditionKey) bool {
	known := map[EditionKey]bool{}
	for _, f := range reg.Frameworks {
		known[EditionKey{Code: f.Code, Version: f.Version}] = true
	}
	seen := map[EditionKey]bool{}
	for _, key := range keys {
		if !known[key] || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}
