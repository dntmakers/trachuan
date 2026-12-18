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
		return GrowthFixture{}, errGrowthInvalidExpectedEmbedder
	}
	if _, err := exactjson.Object(raw); err != nil {
		return GrowthFixture{}, errGrowthJSON
	}
	var f GrowthFixture
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		if strings.HasPrefix(err.Error(), "json: unknown field") {
			return GrowthFixture{}, errGrowthUnknownKey
		}
		return GrowthFixture{}, errGrowthDecode
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return GrowthFixture{}, errGrowthTrailingJSON
	}
	if err := validateGrowthNonNil(f); err != nil {
		return GrowthFixture{}, err
	}
	if !exactjson.MatchesJSON(raw, f) {
		return GrowthFixture{}, errGrowthKeyOrTypeMismatch
	}
	if f.Embedder != expectedEmbedder {
		return GrowthFixture{}, errGrowthFixtureEmbedderDoesNotMatchExpected
	}
	if err := validateGrowthFixture(f); err != nil {
		return GrowthFixture{}, err
	}
	return f, nil
}

func validateGrowthNonNil(f GrowthFixture) error {
	if f.Editions == nil || f.Base == nil || f.Orders == nil || f.CalibrationCases == nil || f.Probes == nil || f.Expectations == nil {
		return errGrowthFixtureHasNullCollection
	}
	for _, ed := range f.Editions {
		if ed.Aliases == nil || ed.Controls == nil {
			return errGrowthEditionHasNullCollection
		}
		for _, c := range ed.Controls {
			if c.Vector == nil {
				return errGrowthControlHasNullVector
			}
		}
	}
	for _, o := range f.Orders {
		if o.Steps == nil {
			return errGrowthOrderHasNullSteps
		}
		for _, s := range o.Steps {
			if s.Add == nil {
				return errGrowthStepHasNullAdditions
			}
		}
	}
	for _, c := range f.CalibrationCases {
		if c.Vector == nil {
			return errGrowthCalibrationCaseHasNullVector
		}
	}
	for _, p := range f.Probes {
		if p.Grants == nil || p.Filters == nil || p.Prefixes == nil || p.Modes == nil || p.Vector == nil {
			return errGrowthProbeHasNullCollection
		}
	}
	for _, exp := range f.Expectations {
		if exp.Pins == nil || exp.Targets == nil {
			return errGrowthExpectationHasNullCollection
		}
	}
	return nil
}

func validateGrowthFixture(f GrowthFixture) error {
	if f.Version != 1 {
		return errGrowthUnsupportedGrowthFixtureVersion
	}
	if !growthIDPattern.MatchString(f.Name) {
		return errGrowthInvalidGrowthFixtureName
	}
	if f.Embedder != "synthetic" && f.Embedder != "service" {
		return errGrowthInvalidGrowthEmbedder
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
		return nil, nil, nil, errGrowthFixtureRequiresAtLeastOneEdition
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
			return nil, nil, nil, errGrowthInvalidEditionIdentity
		}
		if _, dup := byID[ed.ID]; dup {
			return nil, nil, nil, errGrowthDuplicateEditionId
		}
		cv := ed.Code + "\x00" + ed.Version
		if seenCodeVer[cv] {
			return nil, nil, nil, errGrowthDuplicateEdition
		}
		seenCodeVer[cv] = true
		if ed.Name == "" || ed.Publisher == "" || ed.Language == "" || ed.Ordinal <= 0 {
			return nil, nil, nil, errGrowthInvalidEditionMetadata
		}
		if d, err := time.Parse("2006-01-02", ed.Released); err != nil || d.Format("2006-01-02") != ed.Released {
			return nil, nil, nil, errGrowthInvalidEditionReleaseDate
		}
		orderKey := fmt.Sprintf("%s\x00%s\x00%d", ed.Code, ed.Released, ed.Ordinal)
		if seenOrder[orderKey] {
			return nil, nil, nil, errGrowthDuplicateVersionOrder
		}
		seenOrder[orderKey] = true
		switch ed.Access {
		case "free":
			if !validOpenLicense(ed.LicenseKind, ed.LicenseURL) {
				return nil, nil, nil, errGrowthInvalidFreeLicense
			}
		case "licensed":
			licensedCodes[ed.Code] = true
		default:
			return nil, nil, nil, errGrowthInvalidAccess
		}
		localAliases := map[string]bool{}
		for _, alias := range ed.Aliases {
			folded := foldAlias(alias)
			if folded == "" || allCodes[folded] || localAliases[folded] {
				return nil, nil, nil, errGrowthInvalidAlias
			}
			if owner, ok := aliasOwner[folded]; ok && owner != ed.Code {
				return nil, nil, nil, errGrowthDuplicateAlias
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
			return errGrowthInvalidOSCALParserBinding
		}
	case "cis-benchmark":
		if ed.Access != "licensed" || ed.ParserID == "" || ed.ParserRevision == "" {
			return errGrowthInvalidCISBenchmarkBinding
		}
		if _, exists := defaults[ed.ParserID]; exists {
			return errGrowthCISBenchmarkParserOverridesDefaultEntry
		}
		if _, _, known, err := defaults.CISBenchmarkEdition(ed.Code, ed.Version); err != nil || known {
			return errGrowthCISBenchmarkEditionCollidesWithDefaultEntry
		}
		if seenCISParser[ed.ParserID] {
			return errGrowthDuplicateCISBenchmarkParser
		}
		seenCISParser[ed.ParserID] = true
		if ed.FirstEdition && (ed.Ordinal != 1 || ed.Amends != "") {
			return errGrowthInvalidFirstEditionLineage
		}
	default:
		return errGrowthInvalidCitationScheme
	}
	return nil
}

func validateEditionControls(ed GrowthEdition, validator businesskey.Validator, synthetic bool, dims int) (map[string]GrowthControl, error) {
	if len(ed.Controls) == 0 {
		return nil, errGrowthEditionHasNoControls
	}
	seenNorm := map[string]bool{}
	byCitation := make(map[string]GrowthControl, len(ed.Controls))
	for _, c := range ed.Controls {
		if !validator.Valid(ed.Code, ed.Version, c.Citation) {
			return nil, errGrowthInvalidCitation
		}
		normCit := strings.ToUpper(strings.ReplaceAll(c.Citation, " ", ""))
		if ed.CitationScheme == "cis-benchmark" && (!parse.ValidCISBenchmarkCitation(c.Citation) || normCit != c.Citation) {
			return nil, errGrowthInvalidCISBenchmarkCitation
		}
		if seenNorm[normCit] {
			return nil, errGrowthDuplicateCitation
		}
		seenNorm[normCit] = true
		if c.Status != "active" && c.Status != "withdrawn" {
			return nil, errGrowthInvalidStatus
		}
		if c.Title == "" || c.PublisherTitle == "" {
			return nil, errGrowthMissingTitle
		}
		if c.Parent != "" {
			if _, ok := byCitation[c.Parent]; !ok {
				return nil, errGrowthUnknownParent
			}
		}
		if ed.CitationScheme == "oscal-catalog" {
			switch c.Kind {
			case "family":
				if c.Parent != "" || c.Body != "" {
					return nil, errGrowthInvalidFamilyControl
				}
			case "control":
				if c.Parent == "" || byCitation[c.Parent].Kind != "family" {
					return nil, errGrowthInvalidControlParent
				}
			case "enhancement":
				if c.Parent == "" || byCitation[c.Parent].Kind != "control" {
					return nil, errGrowthInvalidEnhancementParent
				}
			default:
				return nil, errGrowthInvalidOSCALKind
			}
		} else if c.Kind != "section" && c.Kind != "recommendation" {
			return nil, errGrowthInvalidCISKind
		}
		if err := validateVectorWeights(c.Vector, synthetic, dims); err != nil {
			return nil, fmt.Errorf("growth control vector: %w", err)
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
