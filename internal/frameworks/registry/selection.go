package registry

import (
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func (f Framework) validateCISBinding(table parse.Table) error {
	sources := make([]string, 0, len(f.Files))
	for _, file := range f.Files {
		sources = append(sources, file.SHA256)
	}
	return table.ValidateCISFrameworkBinding(f.Parser, f.Code, f.Version, f.CitationScheme, f.Access, f.Amends, "", f.Ordinal, sources)
}

func (f Framework) ValidateParserBinding(table parse.Table) error {
	return f.validateCISBinding(table)
}

func (f Framework) SelectedSource() (File, error) { return f.SelectedSourceWithTable(nil) }

func (f Framework) SelectedSourceWithTable(table parse.Table) (File, error) {
	if err := f.validateCISBinding(table); err != nil {
		return File{}, err
	}
	entry, required := table.Requirements(f.Parser)
	role, format := entry.Role, entry.Format
	if !required {
		return File{}, fmt.Errorf("unknown parser")
	}
	if !entry.MatchesEdition(f.Code, f.Version, f.Amends) {
		return File{}, fmt.Errorf("parser edition mismatch")
	}
	if f.ParseSource == "" {
		if !entry.Legacy {
			return File{}, fmt.Errorf("parse source required")
		}
		var found File
		count := 0
		for _, file := range f.Files {
			if file.Role == "catalog" {
				found = file
				count++
			}
		}
		if count != 1 {
			return File{}, fmt.Errorf("expected one catalog")
		}
		if entry.SourceSHA != "" && found.SHA256 != entry.SourceSHA {
			return File{}, fmt.Errorf("invalid parse source fingerprint")
		}
		return found, nil
	}
	var found File
	count := 0
	for _, file := range f.Files {
		if file.Path == f.ParseSource {
			found = file
			count++
		}
	}
	if count != 1 {
		return File{}, fmt.Errorf("parse source not registered uniquely")
	}
	if entry.Legacy || found.Role != role || found.Format != format || (!entry.Legacy && found.SHA256 != entry.SourceSHA) {
		return File{}, fmt.Errorf("invalid parse source type")
	}
	return found, nil
}
