package parse

import "fmt"

func (t Table) ValidateCISFrameworkBinding(name, code, version, scheme, access, amends, supersedes string, ordinal int, sources []string) error {
	id, _, known, err := t.CISBenchmarkEdition(code, version)
	if err != nil {
		return err
	}
	resolvedID := name
	if resolvedID == "" && known {
		resolvedID = id
	}
	var p PDFParser
	if resolvedID != "" {
		p, _ = t.parser(resolvedID)
	}
	check := cisBindingCheck{id: resolvedID, code: code, version: version, scheme: scheme, access: access, amends: amends, supersedes: supersedes, ordinal: ordinal, checkEdition: true, checkRegistry: true}
	if known {
		check.expectedID = id
	}
	if _, err = resolveCISBinding(p, check); err != nil {
		return err
	}
	for _, sha := range sources {
		check.sha, check.checkSource = sha, true
		if _, err = resolveCISBinding(p, check); err != nil {
			return err
		}
	}
	return nil
}

func (t Table) CISBenchmarkEdition(code, version string) (string, PDFParser, bool, error) {
	if t == nil {
		return "", PDFParser{}, false, fmt.Errorf("missing parser table")
	}
	for _, spec := range cisKnownBenchmarks() {
		if spec.code == code && spec.version == version {
			entry, ok := t.Requirements(spec.id)
			if !ok {
				return "", PDFParser{}, false, fmt.Errorf("invalid benchmark parser binding")
			}
			for otherID, other := range t {
				if otherID != spec.id && other.EditionCode == code && other.EditionVersion == version {
					return "", PDFParser{}, false, fmt.Errorf("ambiguous benchmark parser binding")
				}
			}
			return spec.id, entry, true, nil
		}
	}
	var name string
	var match PDFParser
	found := false
	for id, entry := range t {
		if entry.CitationScheme != "cis-benchmark" || entry.EditionCode != code || entry.EditionVersion != version || code == "" || version == "" {
			continue
		}
		validated, ok := t.Requirements(id)
		if id == "" || !ok || found {
			return "", PDFParser{}, false, fmt.Errorf("ambiguous benchmark parser binding")
		}
		name, match, found = id, validated, true
	}
	return name, match, found, nil
}
