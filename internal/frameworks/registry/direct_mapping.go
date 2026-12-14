package registry

import (
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
	"gopkg.in/yaml.v3"
)

type DirectMappingSource struct {
	Name         string
	OwnerCode    string
	OwnerVersion string
	File         File
	Disposition  string
}

func validateWorkbookOwner(owner Framework, table parse.Table) error {
	entry, ok := table.Requirements(owner.Parser)
	if !ok || !entry.MatchesEdition(owner.Code, owner.Version, owner.Amends) {
		return fmt.Errorf("invalid mapping workbook owner parser for %s %s", owner.Code, owner.Version)
	}
	return nil
}

func (r *Registry) DirectMappingSources() ([]DirectMappingSource, error) {
	return r.directMappingSources(nil)
}

func (r *Registry) directMappingSources(table parse.Table) ([]DirectMappingSource, error) {
	for _, version := range r.Frameworks {
		if err := version.validateCISBinding(table); err != nil {
			return nil, err
		}
	}
	if r.Version == 0 || r.Version == 1 {
		for _, version := range r.Frameworks {
			for _, file := range version.Files {
				if file.Role == "mapping workbook" {
					if err := validateWorkbookOwner(version, table); err != nil {
						return nil, err
					}
				}
				if file.DirectMapping != "" {
					return nil, fmt.Errorf("direct mapping disposition requires registry version 2")
				}
			}
		}
		return nil, nil
	}
	if r.Version != 2 {
		return nil, fmt.Errorf("unsupported registry version %d", r.Version)
	}
	seen := map[string]bool{}
	var sources []DirectMappingSource
	for _, version := range r.Frameworks {
		var selected File
		var hasSelected bool
		var catalogName string
		switch version.Parser {
		case "nist-oscal-800-53":
			catalogName = "nist-oscal"
		case "nist-csf-2-xlsx":
			catalogName = "nist-csf"
		}
		if catalogName != "" {
			var err error
			selected, err = version.SelectedSourceWithTable(parse.Default())
			if err != nil {
				return nil, fmt.Errorf("invalid selected direct catalog for %s %s: %w", version.Code, version.Version, err)
			}
			wantFormat := "oscal-json"
			if catalogName == "nist-csf" {
				wantFormat = "xlsx"
			}
			if selected.Role != "catalog" || selected.Format != wantFormat {
				return nil, fmt.Errorf("invalid selected direct catalog for %s %s", version.Code, version.Version)
			}
			hasSelected = true
		}
		for _, file := range version.Files {
			if file.Role == "mapping workbook" {
				if err := validateWorkbookOwner(version, table); err != nil {
					return nil, err
				}
				if file.Format != "xlsx" {
					return nil, fmt.Errorf("invalid mapping workbook format")
				}
				switch file.Parser {
				case "nist-olir", "cis-iso27001", "cis-nistcsf", "cis-nist80053":
				default:
					return nil, fmt.Errorf("unknown registered source")
				}
			}
			var names []string
			if hasSelected && file == selected {
				switch catalogName {
				case "nist-oscal":
					names = []string{"nist-oscal"}
				case "nist-csf":
					names = []string{"nist-csf-withdrawals", "nist-csf-references"}
				}
			}
			if file.Role == "mapping workbook" && file.Parser == "nist-olir" {
				if version.Code != "nist80053" || version.Version != "r5" {
					return nil, fmt.Errorf("invalid nist-olir owner")
				}
				names = []string{"nist-olir"}
			}
			if len(names) == 0 {
				if file.DirectMapping != "" {
					return nil, fmt.Errorf("direct mapping disposition on unsupported file %q", file.Path)
				}
				continue
			}
			if file.DirectMapping != "approved" && file.DirectMapping != "reviewed" {
				return nil, fmt.Errorf("invalid direct mapping disposition for %q", file.Path)
			}
			if file.DirectMapping == "approved" && version.Access != "free" {
				return nil, fmt.Errorf("approved direct mapping requires free owner")
			}
			if file.Role == "catalog" {
				switch names[0] {
				case "nist-oscal":
					if version.Parser != "nist-oscal-800-53" {
						return nil, fmt.Errorf("invalid direct catalog parser")
					}
				case "nist-csf-withdrawals", "nist-csf-references":
					if version.Parser != "nist-csf-2-xlsx" {
						return nil, fmt.Errorf("invalid direct catalog parser")
					}
				}
			}
			for _, name := range names {
				key := version.Code + "\x00" + version.Version + "\x00" + name
				if seen[key] {
					return nil, fmt.Errorf("duplicate direct mapping profile %s %s %s", version.Code, version.Version, name)
				}
				seen[key] = true
				sources = append(sources, DirectMappingSource{Name: name, OwnerCode: version.Code, OwnerVersion: version.Version, File: file, Disposition: file.DirectMapping})
			}
		}
	}
	return sources, nil
}

func validateApprovalNodes(node *yaml.Node) error {
	if node.Kind != yaml.DocumentNode || len(node.Content) != 1 || node.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("registry must be a mapping")
	}
	root := node.Content[0]
	version := 0
	versionCount := 0
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "version" {
			versionCount++
			if versionCount > 1 {
				return fmt.Errorf("duplicate registry version")
			}
			value := root.Content[i+1]
			if value.Kind != yaml.ScalarNode || value.Tag != "!!int" || value.Value != "1" && value.Value != "2" {
				return fmt.Errorf("registry version must be integer 1 or 2")
			}
			if value.Value == "1" {
				version = 1
			} else {
				version = 2
			}
		}
	}
	return validateDispositionNodes(root, version)
}

func validateDispositionNodes(node *yaml.Node, version int) error {
	if node.Kind == yaml.MappingNode {
		dispositionCount := 0
		for i := 0; i+1 < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]
			if key.Value == "direct_mapping" {
				dispositionCount++
				if dispositionCount > 1 {
					return fmt.Errorf("duplicate direct mapping disposition")
				}
				if version != 2 || value.Kind != yaml.ScalarNode || value.Tag != "!!str" || value.Value != "approved" && value.Value != "reviewed" {
					return fmt.Errorf("invalid direct mapping disposition")
				}
			}
			if err := validateDispositionNodes(value, version); err != nil {
				return err
			}
		}
		return nil
	}
	for _, child := range node.Content {
		if err := validateDispositionNodes(child, version); err != nil {
			return err
		}
	}
	return nil
}
