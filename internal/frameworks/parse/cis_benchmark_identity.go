package parse

import "fmt"

func (t Table) CISBenchmarkEdition(code, version string) (string, PDFParser, bool, error) {
	if t == nil {
		t = Default()
	}
	var name string
	var match PDFParser
	found := false
	for id, entry := range t {
		if entry.CitationScheme != "cis-benchmark" || entry.EditionCode != code || entry.EditionVersion != version || code == "" || version == "" {
			continue
		}
		if id == "" || entry.Validate() != nil || found {
			return "", PDFParser{}, false, fmt.Errorf("ambiguous benchmark parser binding")
		}
		name, match, found = id, entry, true
	}
	return name, match, found, nil
}
