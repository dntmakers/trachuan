package parse

import (
	"fmt"
	"strings"

	"danny.vn/trachuan/internal/pdftext"
)

const (
	iso27001SHA  = "e270769945c630894a21f64fd018bcdc586a82281edcd4c29a5d864ddf371b54"
	iso27017SHA  = "baa45e80a596e7eb929fd3450dcf1ea6f96ec07f6cca12aa0efe552c2fe0bf5a"
	iso27018SHA  = "83e63bb508e90238d101d964d6b0d00eabe1e564e32a697181a7dc230ccf7cdf"
	tcvn11930SHA = "9f46c1956803eb0c72c3709832c8442ea7df837c99ad5b8ce68804e583e93f71"
	iso27002SHA  = "1da41b305cce13c7d9150e8ceb520eb13d082d8a80080f9768a5dc9f2900b7e2"
)

type Mapping struct {
	TargetFramework string
	TargetVersion   string
	TargetCitation  string
	Relation        string
	Unresolved      bool
}
type Attributes struct {
	AssetType            string
	SecurityFunction     string
	ImplementationGroups []string
}
type Node struct {
	Citation        string
	CitationNorm    string
	Kind            string
	Parent          int
	Ordinal         int
	Title           string
	PublisherTitle  string
	Body            string
	Status          string
	Mappings        []Mapping
	DroppedMappings int
	Attributes      Attributes
}
type Result struct {
	Nodes            []Node
	InvalidCitations int
	Duplicates       int
}

func Parse(name string, data []byte, code, version string, expected *int) (*Result, error) {
	return Table(nil).ParseCatalog(name, data, code, version, expected)
}

type PDFInputs struct {
	Layout       []string
	BBox         []pdftext.Page
	Replacements int
}

type PDFParser struct {
	CitationScheme   string
	FirstEdition     bool
	Revision         string
	Legacy           bool
	Catalog          func([]byte, string, string, *int) (*Result, error)
	Role             string
	Format           string
	Layout           bool
	BBox             bool
	OCRPages         bool
	Replacement      rune
	SourceSHA        string
	EditionCode      string
	EditionVersion   string
	AmendsCode       string
	AmendsVersion    string
	ReplacementCount int
	Parse            func(PDFInputs, string, *int) (*Result, error)
	parseCallback    func(PDFInputs, string, *int) (*Result, error)
	catalogCallback  func([]byte, string, string, *int) (*Result, error)
	cisBinding       *cisBenchmarkBinding
}

type Table map[string]PDFParser

func Default() Table {
	table := Table{
		"pci-dss-4-0-1-pdf": {Revision: "1", SourceSHA: pciSHA, Role: "text", Format: "pdf", BBox: true, Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			return parsePCIDSS(in.BBox, sha, expected)
		}},
		"cobit-2019-pdf": {Revision: "1", SourceSHA: cobitSHA, Role: "text", Format: "pdf", Layout: true, BBox: true, Replacement: '\a', ReplacementCount: cobitReplacementCount, Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			return parseCOBIT(in.Layout, in.BBox, in.Replacements, sha, expected)
		}},
		"nist-oscal-800-53": {Revision: "1", Legacy: true, Role: "catalog", Catalog: func(data []byte, code, version string, expected *int) (*Result, error) {
			nodes, err := parseOSCAL(data, code, version)
			return finish(nodes, err, expected)
		}},
		"nist-csf-2-xlsx": {Revision: "1", Legacy: true, Role: "catalog", Catalog: func(data []byte, code, version string, expected *int) (*Result, error) {
			nodes, err := parseCSF(data, code, version)
			return finish(nodes, err, expected)
		}},
		"cis-controls-8-xlsx": {Revision: "1", Legacy: true, SourceSHA: "56ee1b73be5d80fa933332f9c5810da35b9d279e7e5ea1c8d67c9faed8a7ef5d", Role: "catalog", Catalog: func(data []byte, code, version string, expected *int) (*Result, error) {
			nodes, err := parseCIS(data)
			return finish(nodes, err, expected)
		}},
		"iso27018-2019-pdf": {Revision: "1", SourceSHA: iso27018SHA, Role: "text", Format: "pdf", Layout: true, Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			return parseISO27018Pages(in.Layout, sha, expected)
		}},
		"iso27017-2015-pdf": {Revision: "1", SourceSHA: iso27017SHA, Role: "text", Format: "pdf", Layout: true, Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			return parseISO27017Pages(in.Layout, sha, expected)
		}},
		"aicpa-tsc-2017-pdf": {Revision: "1", SourceSHA: aicpaSHA, Role: "text", Format: "pdf", Layout: true, Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			return parseAICPAPages(in.Layout, sha, expected)
		}},
		"iso27001-2022-pdf": {Revision: "1", SourceSHA: iso27001SHA, Role: "text", Format: "pdf", Layout: true, Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			return parseISO27001Pages(in.Layout, sha, expected)
		}},
		"iso27001-2022-amd1-pdf": {Revision: "1", SourceSHA: "9a17aec8d8a1d79839bbe0833cc48202b65ed71e478fee0c78e6ba4b2c6dc6a7", EditionCode: "iso27001", EditionVersion: "2022-amd1-2024", AmendsCode: "iso27001", AmendsVersion: "2022", Role: "text", Format: "pdf", Layout: true, Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			return parseISO27001Amd1Pages(in.Layout, sha, expected)
		}},
		"tcvn11930-2017-pdf": {Revision: "1", SourceSHA: tcvn11930SHA, Role: "text", Format: "pdf", Layout: true, Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			return parseTCVN11930Pages(in.Layout, sha, expected)
		}},
		"tcvn14423-2025-ocr": {Revision: "1", SourceSHA: tcvn14423SHA, Role: "text", Format: "pdf", OCRPages: true, Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			return parseTCVN14423Pages(in.Layout, sha, expected)
		}},
		"iso27002-2022-pdf": {Revision: "1", SourceSHA: iso27002SHA, Role: "text", Format: "pdf", Layout: true, Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			return parseISO27002Pages(in.Layout, sha, expected, iso27002Layout{sourceSHA: iso27002SHA, annexColumn: 49, tables: []isoTableRange{{page: 21, first: 31, last: 35}}})
		}},
		"csa-ccm-4-1-xlsx": {Revision: "2", SourceSHA: csaSHA, Role: "catalog", Format: "xlsx", Catalog: func(data []byte, _, _ string, expected *int) (*Result, error) {
			nodes, err := parseCSA(data)
			return finish(nodes, err, expected)
		}},
	}
	for name, entry := range table {
		entry.parseCallback, entry.Parse = entry.Parse, nil
		entry.catalogCallback, entry.Catalog = entry.Catalog, nil
		table[name] = entry
	}
	for _, spec := range cisKnownBenchmarks() {
		table[spec.id] = cisBenchmarkPDF(spec.code, spec.version, spec.revision, spec.sha, spec.profile())
	}
	return table
}

func (t Table) Clone() Table {
	if t == nil {
		return Default()
	}
	copy := make(Table, len(t))
	for name, entry := range t {
		copy[name] = entry
	}
	return copy
}

func (p PDFParser) MatchesEdition(code, version, amends string) bool {
	if _, err := resolveCISBinding(p, cisBindingCheck{code: code, version: version, checkEdition: true}); err != nil {
		return false
	}
	return p.EditionCode == "" || (p.EditionCode == code && p.EditionVersion == version && ((p.AmendsCode == "" && amends == "") || (p.AmendsCode == code && p.AmendsVersion == amends)))
}

func (p PDFParser) Validate() error {
	hasPDF := p.Parse != nil || p.parseCallback != nil || p.cisBinding != nil
	hasCatalog := p.Catalog != nil || p.catalogCallback != nil
	if (p.EditionCode == "") != (p.EditionVersion == "") || (p.AmendsCode == "") != (p.AmendsVersion == "") || (p.AmendsCode != "" && p.EditionCode == "") {
		return fmt.Errorf("invalid parser configuration")
	}
	if (hasPDF || !p.Legacy || p.SourceSHA != "") && (len(p.SourceSHA) != 64 || strings.Trim(p.SourceSHA, "0123456789abcdef") != "") {
		return fmt.Errorf("invalid parser configuration")
	}
	if p.Replacement == 0 {
		if p.ReplacementCount != 0 {
			return fmt.Errorf("invalid parser configuration")
		}
	} else if p.Replacement != '\a' || !p.BBox || p.ReplacementCount <= 0 {
		return fmt.Errorf("invalid parser configuration")
	}
	if _, err := resolveCISBinding(p, cisBindingCheck{}); err != nil {
		return fmt.Errorf("invalid parser configuration")
	}
	if p.Revision == "" || hasPDF == hasCatalog {
		return fmt.Errorf("invalid parser configuration")
	}
	if hasPDF {
		if p.Legacy || p.Role != "text" || p.Format != "pdf" || (!p.Layout && !p.BBox && !p.OCRPages) || (p.OCRPages && (p.Layout || p.BBox)) {
			return fmt.Errorf("invalid parser configuration")
		}
	} else if p.Layout || p.BBox || p.OCRPages || p.Role != "catalog" || (p.Legacy && p.Format != "") || (!p.Legacy && p.Format == "") {
		return fmt.Errorf("invalid parser configuration")
	}
	return nil
}

func (t Table) Validate() error {
	if t == nil {
		t = Default()
	}
	for name, entry := range t {
		if name == "" {
			return fmt.Errorf("invalid parser configuration")
		}
		if err := entry.Validate(); err != nil {
			return err
		}
		if _, err := resolveCISBinding(entry, cisBindingCheck{id: name}); err != nil {
			return fmt.Errorf("invalid parser configuration")
		}
	}
	return nil
}

func (t Table) parser(name string) (PDFParser, bool) {
	if t == nil {
		t = Default()
	}
	p, ok := t[name]
	if !ok || p.Validate() != nil {
		return PDFParser{}, false
	}
	if _, err := resolveCISBinding(p, cisBindingCheck{id: name}); err != nil {
		return PDFParser{}, false
	}
	return p, true
}

func (t Table) Requirements(name string) (PDFParser, bool) {
	p, ok := t.parser(name)
	if !ok {
		return PDFParser{}, false
	}
	p.Parse, p.Catalog = nil, nil
	p.parseCallback, p.catalogCallback = nil, nil
	return p, true
}

func (t Table) ValidateCISRegistryBinding(name, code, version string, sources []string) error {
	var p PDFParser
	if name != "" {
		p, _ = t.parser(name)
	}
	check := cisBindingCheck{id: name, code: code, version: version, checkEdition: true}
	if _, err := resolveCISBinding(p, check); err != nil {
		return err
	}
	for _, sha := range sources {
		check.sha, check.checkSource = sha, true
		if _, err := resolveCISBinding(p, check); err != nil {
			return err
		}
	}
	return nil
}

func (t Table) NeedsPDF(name string) bool {
	p, ok := t.parser(name)
	return ok && (p.Parse != nil || p.parseCallback != nil || p.cisBinding != nil) && (p.Layout || p.BBox)
}

func (t Table) ParseCatalog(name string, data []byte, code, version string, expected *int) (*Result, error) {
	return t.dispatch(parseRequest{name: name, code: code, version: version, data: data, expected: expected, catalog: true, checkEdition: true})
}

func ValidateCount(result *Result, expected *int) error {
	if expected == nil {
		return fmt.Errorf("expected control count unset")
	}
	if *expected <= 0 || result == nil || len(result.Nodes) != *expected {
		return fmt.Errorf("control count mismatch")
	}
	return nil
}

func ValidateOCRResult(result *Result, expected *int) error {
	if result == nil || result.InvalidCitations != 0 || result.Duplicates != 0 {
		return fmt.Errorf("invalid parser result")
	}
	if err := validate(result.Nodes, expected); err != nil {
		return err
	}
	for _, n := range result.Nodes {
		if n.CitationNorm != strings.ToUpper(strings.ReplaceAll(n.Citation, " ", "")) {
			return fmt.Errorf("invalid citation normalization")
		}
	}
	return nil
}

func (t Table) ParsePDF(name string, inputs PDFInputs, sourceSHA string, expected *int) (*Result, error) {
	return t.dispatch(parseRequest{name: name, inputs: inputs, sha: sourceSHA, expected: expected})
}

func ParsePages(name string, pages []string, code, version, sourceSHA string, expected *int) (*Result, error) {
	return Table(nil).dispatch(parseRequest{name: name, code: code, version: version, sha: sourceSHA, inputs: PDFInputs{Layout: pages}, expected: expected, checkEdition: true})
}

func parseISO27002Pages(pages []string, sourceSHA string, expected *int, layout iso27002Layout) (*Result, error) {
	if sourceSHA != layout.sourceSHA {
		return nil, fmt.Errorf("source fingerprint mismatch")
	}
	const maxPageBytes = 50_000_000
	total := 0
	for _, page := range pages {
		if len(page) > maxPageBytes-total {
			return nil, fmt.Errorf("page text limit exceeded")
		}
		total += len(page)
	}
	nodes, err := parseISO27002(pages, layout)
	return finish(nodes, err, expected)
}

func finish(nodes []Node, err error, expected *int) (*Result, error) {
	if err != nil && len(nodes) == 0 {
		return nil, err
	}
	result := &Result{Nodes: nodes}
	seen := map[string]bool{}
	for i := range nodes {
		n := &nodes[i]
		n.CitationNorm = strings.ToUpper(strings.ReplaceAll(n.Citation, " ", ""))
		if !validCitation(n.Citation) {
			result.InvalidCitations++
		}
		if seen[n.CitationNorm] {
			result.Duplicates++
		}
		seen[n.CitationNorm] = true
	}
	if err != nil {
		return result, err
	}
	if err = validateResult(result, expected); err != nil {
		return result, err
	}
	return result, nil
}
func validCitation(s string) bool {
	if len(s) < 1 || len(s) > 64 || strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") || strings.Contains(s, "  ") {
		return false
	}
	for _, c := range []byte(s) {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}
func validate(nodes []Node, expected *int) error {
	r := &Result{Nodes: nodes}
	seen := map[string]bool{}
	for _, n := range nodes {
		norm := strings.ToUpper(strings.ReplaceAll(n.Citation, " ", ""))
		if !validCitation(n.Citation) {
			r.InvalidCitations++
		}
		if seen[norm] {
			r.Duplicates++
		}
		seen[norm] = true
	}
	return validateResult(r, expected)
}
func validateResult(r *Result, expected *int) error {
	if r.InvalidCitations > 0 || r.Duplicates > 0 {
		return fmt.Errorf("invalid or duplicate citations")
	}
	if expected == nil {
		return fmt.Errorf("expected control count unset")
	}
	if *expected <= 0 {
		return fmt.Errorf("invalid expected control count")
	}
	if len(r.Nodes) != *expected {
		return fmt.Errorf("control count mismatch")
	}
	return nil
}
