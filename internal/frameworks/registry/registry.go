package registry

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/parse"

	"golang.org/x/text/cases"
	"gopkg.in/yaml.v3"
)

var (
	codePattern    = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	versionPattern = regexp.MustCompile(`^[0-9a-z]+([.+-][0-9a-z]+)*$`)
	hashPattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type Registry struct {
	ParserTable      parse.Table         `yaml:"-" json:"-"`
	Version          int                 `yaml:"version,omitempty"`
	Frameworks       []Framework         `yaml:"frameworks"`
	OCRProviderTerms map[string]OCRTerms `yaml:"ocr_provider_terms"`
	OCRCaps          []OCRCap            `yaml:"ocr_caps"`
}
type Framework struct {
	Code             string   `yaml:"code"`
	Version          string   `yaml:"version"`
	Amends           string   `yaml:"amends,omitempty"`
	Name             string   `yaml:"name"`
	Publisher        string   `yaml:"publisher"`
	Language         string   `yaml:"language"`
	Access           string   `yaml:"access"`
	LicenceKind      string   `yaml:"licence_kind"` //nolint:misspell // Registry field follows the design.
	LicenceURL       string   `yaml:"licence_url"`  //nolint:misspell // Registry field follows the design.
	Released         *string  `yaml:"released"`
	Ordinal          int      `yaml:"ordinal"`
	CitationScheme   string   `yaml:"citation_scheme"`
	Aliases          []string `yaml:"aliases"`
	Files            []File   `yaml:"files"`
	Parser           string   `yaml:"parser"`
	ParseSource      string   `yaml:"parse_source"`
	ExpectedControls *int     `yaml:"expected_controls"`
	OCR              *OCR     `yaml:"ocr,omitempty"`
}
type File struct {
	Path          string `yaml:"path"`
	SHA256        string `yaml:"sha256"`
	Size          int64  `yaml:"size"`
	Role          string `yaml:"role"`
	Format        string `yaml:"format"`
	Parser        string `yaml:"parser"`
	DirectMapping string `yaml:"direct_mapping,omitempty"`
}

func ParseWithTable(r io.Reader, table parse.Table) (*Registry, error) {
	return parseRegistry(r, table, false)
}

func ValidCode(code string) bool { return codePattern.MatchString(code) }

func ValidVersion(version string) bool { return versionPattern.MatchString(version) }

func ParseForCapture(r io.Reader, table parse.Table) (*Registry, error) {
	return parseRegistry(r, table, true)
}

func parseRegistry(r io.Reader, table parse.Table, shapeOnly bool) (*Registry, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read registry: %w", err)
	}
	node, err := SafeYAML(data)
	if err != nil {
		return nil, err
	}
	if err := validateApprovalNodes(node); err != nil {
		return nil, err
	}
	if err := validateOCRNodes(node); err != nil {
		return nil, err
	}
	if err := validateOCRCapNodes(node); err != nil {
		return nil, err
	}
	if err := validateTermsShape(node); err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	reg := Registry{ParserTable: table}
	if err := dec.Decode(&reg); err != nil {
		return nil, fmt.Errorf("decode registry: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("multiple registry documents")
		}
		return nil, fmt.Errorf("decode registry: %w", err)
	}
	if err := reg.validateWithTable(table, shapeOnly); err != nil {
		return nil, fmt.Errorf("validate registry: %w", err)
	}
	return &reg, nil
}

func normalized(s string) string { return cases.Fold().String(strings.Join(strings.Fields(s), " ")) }

func (r *Registry) ValidateWithTable(table parse.Table) error {
	return r.validateWithTable(table, false)
}

func (r *Registry) validateWithTable(table parse.Table, shapeOnly bool) error {
	if table == nil {
		return fmt.Errorf("missing parser table")
	}
	if r.Version < 0 || r.Version > 2 {
		return fmt.Errorf("unsupported registry version %d", r.Version)
	}
	if shapeOnly {
		for id := range r.OCRProviderTerms {
			if !codePattern.MatchString(id) {
				return fmt.Errorf("invalid OCR terms ID %q", id)
			}
		}
	} else if err := ValidateOCRTerms(r.OCRProviderTerms); err != nil {
		return err
	}
	if err := r.validateOCRCaps(); err != nil {
		return err
	}
	versions := map[string]bool{}
	paths := map[string]bool{}
	hashes := map[string]bool{}
	orders := map[string]bool{}
	aliases := map[string]string{}
	codes := map[string]bool{}
	for _, f := range r.Frameworks {
		codes[normalized(f.Code)] = true
	}
	for _, f := range r.Frameworks {
		if !codePattern.MatchString(f.Code) || !versionPattern.MatchString(f.Version) {
			return fmt.Errorf("invalid framework identity %q %q", f.Code, f.Version)
		}
		key := f.Code + "\x00" + f.Version
		if versions[key] {
			return fmt.Errorf("duplicate version %q", key)
		}
		versions[key] = true
		if f.Name == "" || f.Publisher == "" || f.Language == "" || f.CitationScheme == "" {
			return fmt.Errorf("missing framework metadata for %s", f.Code)
		}
		if f.Access != "free" && f.Access != "licensed" {
			return fmt.Errorf("invalid access for %s", f.Code)
		}
		if f.Access == "free" {
			u, err := url.Parse(f.LicenceURL)
			if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || !openLicence(f.LicenceKind) {
				return fmt.Errorf("invalid free license for %s", f.Code)
			}
		}
		if f.ExpectedControls != nil && *f.ExpectedControls <= 0 {
			return fmt.Errorf("invalid count for %s", f.Code)
		}
		if f.Amends != "" && f.Released == nil {
			return fmt.Errorf("amendment release date missing")
		}
		date := ""
		if f.Released != nil {
			date = *f.Released
			if _, err := time.Parse("2006-01-02", date); err != nil {
				return fmt.Errorf("invalid release date: %w", err)
			}
		}
		if f.Ordinal <= 0 {
			return fmt.Errorf("invalid ordinal for %s", f.Code)
		}
		order := fmt.Sprintf("%s\x00%s\x00%d", f.Code, date, f.Ordinal)
		if orders[order] {
			return fmt.Errorf("duplicate version order for %s", f.Code)
		}
		orders[order] = true
		local := map[string]bool{}
		for _, a := range f.Aliases {
			n := normalized(a)
			if n == "" || codes[n] || local[n] {
				return fmt.Errorf("invalid alias %q", a)
			}
			if owner, ok := aliases[n]; ok && owner != f.Code {
				return fmt.Errorf("duplicate alias %q", a)
			}
			aliases[n] = f.Code
			local[n] = true
		}
		for _, file := range f.Files {
			if !validPath(file.Path) || paths[file.Path] || hashes[file.SHA256] || !hashPattern.MatchString(file.SHA256) || file.Size <= 0 || file.Format == "" {
				return fmt.Errorf("invalid file %q", file.Path)
			}
			switch file.Role {
			case "text", "catalog", "mapping workbook", "guide", "change log":
			default:
				return fmt.Errorf("invalid role %q", file.Role)
			}
			if file.Role == "mapping workbook" {
				if err := validateWorkbookOwner(f, table); err != nil {
					return err
				}
				if file.Format != "xlsx" {
					return fmt.Errorf("invalid mapping workbook format")
				}
				switch file.Parser {
				case "nist-olir", "cis-iso27001", "cis-nistcsf", "cis-nist80053":
				default:
					return fmt.Errorf("invalid mapping parser")
				}
			} else if file.Parser != "" {
				return fmt.Errorf("parser on non-mapping file")
			}
			paths[file.Path] = true
			hashes[file.SHA256] = true
		}
		if err := f.validateCISBinding(table); err != nil {
			return fmt.Errorf("invalid benchmark source binding: %w", err)
		}
		if err := f.validateOCR(table); err != nil {
			return fmt.Errorf("invalid OCR for %s: %w", f.Code, err)
		}
		entry, required := table.Requirements(f.Parser)
		if f.ParseSource != "" || (required && !entry.Legacy) {
			if _, err := f.SelectedSourceWithTable(table); err != nil {
				return fmt.Errorf("invalid parse source for %s", f.Code)
			}
		}
	}
	if len(r.Frameworks) == 0 {
		return fmt.Errorf("empty registry")
	}
	if _, err := r.DirectMappingSources(table); err != nil {
		return err
	}
	return nil
}

func openLicence(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "public-domain", "cc0", "cc0 1.0", "cc0-1.0", "cc by", "cc by 4.0", "cc by-sa", "cc by-sa 4.0", "cc-by", "cc-by-4.0", "cc-by-sa", "cc-by-sa-4.0":
		return true
	}
	return false
}

func SafeYAML(data []byte) (*yaml.Node, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("YAML must be UTF-8")
	}
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, fmt.Errorf("decode YAML: %w", err)
	}
	text := strings.TrimPrefix(string(data), "\xef\xbb\xbf")
	lines := strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n", string(rune(0x85)), "\n", string(rune(0x2028)), "\n", string(rune(0x2029)), "\n").Replace(text), "\n")
	source := make([][]rune, len(lines))
	for i, line := range lines {
		source[i] = []rune(line)
	}
	if err := validateYAMLSyntax(&node, source); err != nil {
		return nil, err
	}
	return &node, nil
}

func validateYAMLSyntax(node *yaml.Node, source [][]rune) error {
	explicitTag := node.Line > 0 && node.Line <= len(source) && node.Column > 0 && node.Column <= len(source[node.Line-1]) && source[node.Line-1][node.Column-1] == '!'
	if explicitTag || node.Tag == "!!merge" || node.Kind == yaml.AliasNode || node.Anchor != "" || node.Style&yaml.TaggedStyle != 0 {
		return fmt.Errorf("registry tags, anchors, aliases and merge keys are not supported")
	}
	for _, child := range node.Content {
		if err := validateYAMLSyntax(child, source); err != nil {
			return err
		}
	}
	return nil
}
