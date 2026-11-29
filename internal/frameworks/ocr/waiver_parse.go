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
	if len(data) > build.MaxOCRWaiverBytes {
		return nil, errors.New("OCR waiver file too large")
	}
	node, err := registry.SafeYAML(data)
	if err != nil {
		return nil, err
	}
	if len(node.Content) != 1 {
		return nil, errors.New("invalid waiver document")
	}
	root := node.Content[0]
	if err = waiverMapping(root, map[string]string{"schema_version": "!!int", "waivers": "!!seq"}); err != nil {
		return nil, err
	}
	editions := waiverField(root, "waivers")
	for _, edition := range editions.Content {
		if err = waiverMapping(edition, map[string]string{"code": "!!str", "version": "!!str", "pdf_sha256": "!!str", "check_manifest_sha256": "!!str", "findings": "!!seq"}); err != nil {
			return nil, err
		}
		for _, finding := range waiverField(edition, "findings").Content {
			if err = waiverMapping(finding, map[string]string{"finding_sha256": "!!str", "page_reading": "!!str", "rationale": "!!str"}); err != nil {
				return nil, err
			}
		}
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var result waiverFile
	if err = dec.Decode(&result); err != nil {
		return nil, fmt.Errorf("decode waivers: %w", err)
	}
	var extra any
	if err = dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("multiple or invalid waiver documents")
	}
	if result.SchemaVersion != 1 || reg == nil {
		return nil, errors.New("invalid waiver version or registry")
	}
	known := map[[2]string]bool{}
	for _, f := range reg.Frameworks {
		known[[2]string{f.Code, f.Version}] = true
	}
	seen := map[[2]string]bool{}
	for _, w := range result.Waivers {
		key := [2]string{w.Code, w.Version}
		if !known[key] || seen[key] || !validHex(w.PDFSHA256, 64) || !validHex(w.CheckManifestSHA256, 64) {
			return nil, errors.New("invalid waiver edition")
		}
		seen[key] = true
	}
	return &result, nil
}
