package registry

import (
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
)

func (f Framework) ValidateParserBinding(table parse.Table) error {
	id, knownEntry, known, err := table.CISBenchmarkEdition(f.Code, f.Version)
	if err != nil {
		return err
	}
	if known {
		if f.Access != "licensed" || f.CitationScheme != "cis-benchmark" || (knownEntry.FirstEdition && (f.Ordinal != 1 || f.Amends != "")) || !knownEntry.MatchesEdition(f.Code, f.Version, f.Amends) || (f.Parser != "" && f.Parser != id) {
			return fmt.Errorf("invalid benchmark parser binding")
		}
	}
	if f.CitationScheme == "cis-benchmark" && f.Access != "licensed" {
		return fmt.Errorf("invalid benchmark parser binding")
	}
	if f.Parser == "" {
		return nil
	}
	entry, ok := table.Requirements(f.Parser)
	if f.CitationScheme == "cis-benchmark" || (ok && entry.CitationScheme == "cis-benchmark") {
		if !ok || !known || f.Parser != id || f.CitationScheme != "cis-benchmark" || entry.CitationScheme != "cis-benchmark" || !entry.MatchesEdition(f.Code, f.Version, f.Amends) {
			return fmt.Errorf("invalid benchmark parser binding")
		}
	}
	return nil
}

func (f Framework) SelectedSource() (File, error) { return f.SelectedSourceWithTable(nil) }

func (f Framework) SelectedSourceWithTable(table parse.Table) (File, error) {
	entry, required := table.Requirements(f.Parser)
	role, format := entry.Role, entry.Format
	if !required {
		return File{}, fmt.Errorf("unknown parser")
	}
	if err := f.ValidateParserBinding(table); err != nil {
		return File{}, err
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
