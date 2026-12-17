//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/parse"
	"golang.org/x/text/cases"
)

var (
	growthIDPattern      = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	growthCodePattern    = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	growthVersionPattern = regexp.MustCompile(`^[0-9a-z]+([.+-][0-9a-z]+)*$`)
)

func DecodeGrowthFixture(raw []byte, expectedEmbedder string) (GrowthFixture, error) {
	if expectedEmbedder != GrowthEmbedderSynthetic && expectedEmbedder != GrowthEmbedderService {
		return GrowthFixture{}, fmt.Errorf("invalid expected embedder %q", expectedEmbedder)
	}
	if _, err := exactjson.Object(raw); err != nil {
		return GrowthFixture{}, fmt.Errorf("decode growth fixture: %w", err)
	}
	var f GrowthFixture
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return GrowthFixture{}, fmt.Errorf("decode growth fixture: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return GrowthFixture{}, fmt.Errorf("decode growth fixture: trailing JSON")
	}
	if err := validateGrowthNonNil(f); err != nil {
		return GrowthFixture{}, err
	}
	if !exactjson.MatchesJSON(raw, f) {
		return GrowthFixture{}, fmt.Errorf("decode growth fixture: key or type mismatch")
	}
	if f.Embedder != expectedEmbedder {
		return GrowthFixture{}, fmt.Errorf("growth fixture embedder %q does not match expected %q", f.Embedder, expectedEmbedder)
	}
	if err := validateGrowthFixture(f); err != nil {
		return GrowthFixture{}, err
	}
	return f, nil
}

func validateGrowthNonNil(f GrowthFixture) error {
	if f.Editions == nil || f.Base == nil || f.Orders == nil || f.CalibrationCases == nil || f.Probes == nil || f.Expectations == nil {
		return fmt.Errorf("growth fixture has null collection")
	}
	for _, ed := range f.Editions {
		if ed.Aliases == nil || ed.Controls == nil {
			return fmt.Errorf("growth edition %q has null collection", ed.ID)
		}
		for _, c := range ed.Controls {
			if c.Vector == nil {
				return fmt.Errorf("growth control %s/%s has null vector", ed.ID, c.Citation)
			}
		}
	}
	for _, o := range f.Orders {
		if o.Steps == nil {
			return fmt.Errorf("growth order %q has null steps", o.Name)
		}
		for _, s := range o.Steps {
			if s.Add == nil {
				return fmt.Errorf("growth step %q has null additions", s.Prefix)
			}
		}
	}
	for _, c := range f.CalibrationCases {
		if c.Vector == nil {
			return fmt.Errorf("calibration case %q has null vector", c.ID)
		}
	}
	for _, p := range f.Probes {
		if p.Grants == nil || p.Filters == nil || p.Prefixes == nil || p.Modes == nil || p.Vector == nil {
			return fmt.Errorf("growth probe %q has null collection", p.ID)
		}
	}
	for _, exp := range f.Expectations {
		if exp.Pins == nil || exp.Targets == nil {
			return fmt.Errorf("growth expectation %q has null collection", exp.ProbeID)
		}
	}
	return nil
}

func validateGrowthFixture(f GrowthFixture) error {
	if f.Version != 1 {
		return fmt.Errorf("unsupported growth fixture version %d", f.Version)
	}
	if !growthIDPattern.MatchString(f.Name) {
		return fmt.Errorf("invalid growth fixture name %q", f.Name)
	}
	if f.Embedder != "synthetic" && f.Embedder != "service" {
		return fmt.Errorf("invalid growth embedder %q", f.Embedder)
	}
	synthetic := f.Embedder == "synthetic"
	dims := embedding.DocumentRecipe1().Dimensions
	editionsByID, controlsByEdition, licensedCodes, err := validateGrowthEditions(f.Editions, synthetic, dims)
	if err != nil {
		return err
	}
	prefixInfo, err := validateGrowthPrefixes(f, editionsByID, controlsByEdition)
	if err != nil {
		return err
	}
	calIDs, calQuestions, err := validateGrowthCalibration(f.CalibrationCases, prefixInfo["base"], editionsByID, controlsByEdition, synthetic, dims)
	if err != nil {
		return err
	}
	probesByID, err := validateGrowthProbes(f.Probes, prefixInfo, licensedCodes, calIDs, calQuestions, synthetic, dims)
	if err != nil {
		return err
	}
	return validateGrowthExpectations(f.Expectations, probesByID, prefixInfo, editionsByID, controlsByEdition)
}

type validatedPrefix struct {
	editions map[string]bool
	codes    map[string]bool
	versions map[string]bool
	handles  map[string]bool
}

func validateGrowthEditions(editions []GrowthEdition, synthetic bool, dims int) (map[string]GrowthEdition, map[string]map[string]GrowthControl, map[string]bool, error) {
	if len(editions) == 0 {
		return nil, nil, nil, fmt.Errorf("growth fixture requires at least one edition")
	}
	defaults := parse.Default()
	validator := businesskey.New()
	byID := make(map[string]GrowthEdition, len(editions))
	controlsByEdition := make(map[string]map[string]GrowthControl, len(editions))
	licensedCodes := map[string]bool{}
	seenCodeVer := map[string]bool{}
	seenOrder := map[string]bool{}
	seenCISParser := map[string]bool{}
	allCodes := map[string]bool{}
	aliasOwner := map[string]string{}
	for _, ed := range editions {
		allCodes[foldAlias(ed.Code)] = true
	}
	for _, ed := range editions {
		if !growthIDPattern.MatchString(ed.ID) || !growthCodePattern.MatchString(ed.Code) || !growthVersionPattern.MatchString(ed.Version) {
			return nil, nil, nil, fmt.Errorf("invalid edition identity %q", ed.ID)
		}
		if _, dup := byID[ed.ID]; dup {
			return nil, nil, nil, fmt.Errorf("duplicate edition id %q", ed.ID)
		}
		cv := ed.Code + "\x00" + ed.Version
		if seenCodeVer[cv] {
			return nil, nil, nil, fmt.Errorf("duplicate edition %s %s", ed.Code, ed.Version)
		}
		seenCodeVer[cv] = true
		if ed.Name == "" || ed.Publisher == "" || ed.Language == "" || ed.Ordinal <= 0 {
			return nil, nil, nil, fmt.Errorf("invalid edition metadata %q", ed.ID)
		}
		if d, err := time.Parse("2006-01-02", ed.Released); err != nil || d.Format("2006-01-02") != ed.Released {
			return nil, nil, nil, fmt.Errorf("invalid edition release date %q", ed.ID)
		}
		orderKey := fmt.Sprintf("%s\x00%s\x00%d", ed.Code, ed.Released, ed.Ordinal)
		if seenOrder[orderKey] {
			return nil, nil, nil, fmt.Errorf("duplicate version order for %q", ed.ID)
		}
		seenOrder[orderKey] = true
		switch ed.Access {
		case "free":
			if !validOpenLicense(ed.LicenseKind, ed.LicenseURL) {
				return nil, nil, nil, fmt.Errorf("invalid free license for %q", ed.ID)
			}
		case "licensed":
			licensedCodes[ed.Code] = true
		default:
			return nil, nil, nil, fmt.Errorf("invalid access %q for %q", ed.Access, ed.ID)
		}
		localAliases := map[string]bool{}
		for _, alias := range ed.Aliases {
			folded := foldAlias(alias)
			if folded == "" || allCodes[folded] || localAliases[folded] {
				return nil, nil, nil, fmt.Errorf("invalid alias %q on %q", alias, ed.ID)
			}
			if owner, ok := aliasOwner[folded]; ok && owner != ed.Code {
				return nil, nil, nil, fmt.Errorf("duplicate alias %q", alias)
			}
			aliasOwner[folded] = ed.Code
			localAliases[folded] = true
		}
		if err := validateEditionParser(ed, defaults, seenCISParser); err != nil {
			return nil, nil, nil, err
		}
		controls, err := validateEditionControls(ed, validator, synthetic, dims)
		if err != nil {
			return nil, nil, nil, err
		}
		byID[ed.ID] = ed
		controlsByEdition[ed.ID] = controls
	}
	return byID, controlsByEdition, licensedCodes, nil
}

func validateEditionParser(ed GrowthEdition, defaults parse.Table, seenCISParser map[string]bool) error {
	switch ed.CitationScheme {
	case "oscal-catalog":
		if ed.ParserID != "nist-oscal-800-53" || ed.ParserRevision != "1" || ed.FirstEdition {
			return fmt.Errorf("invalid oscal parser binding on %q", ed.ID)
		}
	case "cis-benchmark":
		if ed.Access != "licensed" || ed.ParserID == "" || ed.ParserRevision == "" {
			return fmt.Errorf("invalid cis-benchmark binding on %q", ed.ID)
		}
		if _, exists := defaults[ed.ParserID]; exists {
			return fmt.Errorf("cis-benchmark parser %q overrides default entry", ed.ParserID)
		}
		if _, _, known, err := defaults.CISBenchmarkEdition(ed.Code, ed.Version); err != nil || known {
			return fmt.Errorf("cis-benchmark edition %s %s collides with default entry", ed.Code, ed.Version)
		}
		if seenCISParser[ed.ParserID] {
			return fmt.Errorf("duplicate cis-benchmark parser %q", ed.ParserID)
		}
		seenCISParser[ed.ParserID] = true
		if ed.FirstEdition && (ed.Ordinal != 1 || ed.Amends != "") {
			return fmt.Errorf("invalid first_edition lineage on %q", ed.ID)
		}
	default:
		return fmt.Errorf("invalid citation_scheme %q on %q", ed.CitationScheme, ed.ID)
	}
	return nil
}

func validateEditionControls(ed GrowthEdition, validator businesskey.Validator, synthetic bool, dims int) (map[string]GrowthControl, error) {
	if len(ed.Controls) == 0 {
		return nil, fmt.Errorf("edition %q has no controls", ed.ID)
	}
	seenNorm := map[string]bool{}
	byCitation := make(map[string]GrowthControl, len(ed.Controls))
	for _, c := range ed.Controls {
		if !validator.Valid(ed.Code, ed.Version, c.Citation) {
			return nil, fmt.Errorf("invalid citation %q on %q", c.Citation, ed.ID)
		}
		normCit := strings.ToUpper(strings.ReplaceAll(c.Citation, " ", ""))
		if ed.CitationScheme == "cis-benchmark" && (!parse.ValidCISBenchmarkCitation(c.Citation) || normCit != c.Citation) {
			return nil, fmt.Errorf("invalid cis-benchmark citation %q on %q", c.Citation, ed.ID)
		}
		if seenNorm[normCit] {
			return nil, fmt.Errorf("duplicate citation %q on %q", c.Citation, ed.ID)
		}
		seenNorm[normCit] = true
		if c.Status != "active" && c.Status != "withdrawn" {
			return nil, fmt.Errorf("invalid status %q on %q/%s", c.Status, ed.ID, c.Citation)
		}
		if c.Title == "" || c.PublisherTitle == "" {
			return nil, fmt.Errorf("missing title on %q/%s", ed.ID, c.Citation)
		}
		if c.Parent != "" {
			if _, ok := byCitation[c.Parent]; !ok {
				return nil, fmt.Errorf("unknown parent %q on %q/%s", c.Parent, ed.ID, c.Citation)
			}
		}
		if ed.CitationScheme == "oscal-catalog" {
			switch c.Kind {
			case "family":
				if c.Parent != "" || c.Body != "" {
					return nil, fmt.Errorf("invalid family control %q/%s", ed.ID, c.Citation)
				}
			case "control":
				if c.Parent == "" || byCitation[c.Parent].Kind != "family" {
					return nil, fmt.Errorf("invalid control parent %q/%s", ed.ID, c.Citation)
				}
			case "enhancement":
				if c.Parent == "" || byCitation[c.Parent].Kind != "control" {
					return nil, fmt.Errorf("invalid enhancement parent %q/%s", ed.ID, c.Citation)
				}
			default:
				return nil, fmt.Errorf("invalid oscal kind %q on %q/%s", c.Kind, ed.ID, c.Citation)
			}
		} else if c.Kind != "section" && c.Kind != "recommendation" {
			return nil, fmt.Errorf("invalid cis kind %q on %q/%s", c.Kind, ed.ID, c.Citation)
		}
		if err := validateVectorWeights(c.Vector, synthetic, dims); err != nil {
			return nil, fmt.Errorf("control %q/%s: %w", ed.ID, c.Citation, err)
		}
		byCitation[c.Citation] = c
	}
	return byCitation, nil
}

func foldAlias(s string) string {
	return cases.Fold().String(strings.Join(strings.Fields(s), " "))
}

func validOpenLicense(kind, rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "public-domain", "cc0", "cc0 1.0", "cc0-1.0", "cc by", "cc by 4.0", "cc by-sa", "cc by-sa 4.0", "cc-by", "cc-by-4.0", "cc-by-sa", "cc-by-sa-4.0":
		return true
	}
	return false
}
