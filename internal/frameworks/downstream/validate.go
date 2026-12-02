package downstream

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/lawkey"
	"danny.vn/trachuan/internal/releaseverify"
)

var (
	keyValidator   = businesskey.New()
	lawRelPattern  = regexp.MustCompile(`^[0-9]{8}(_[1-9][0-9]*)?$`)
	countryPattern = regexp.MustCompile(`^[a-z]{2}$`)
	sha256Pattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func validFrameworksRel(s string) bool {
	return releaseverify.ValidFrameworksRelease(s)
}

func validLawRel(s string) bool {
	if !lawRelPattern.MatchString(s) || strings.HasPrefix(s, "0000") {
		return false
	}
	t, err := time.Parse("20060102", s[:8])
	return err == nil && t.Format("20060102") == s[:8]
}

func validDate(s string) bool {
	if len(s) != 10 || strings.HasPrefix(s, "0000") {
		return false
	}
	t, err := time.Parse("2006-01-02", s)
	return err == nil && t.Format("2006-01-02") == s
}

func validLawCountry(country string) bool {
	return countryPattern.MatchString(country) && lawkey.DocumentKey(country+":x")
}

func validVersionKey(k VersionKey) bool {
	return keyValidator.Valid(k.Code, k.Version, "1")
}

func validControlKey(k ControlKey) bool {
	return keyValidator.Valid(k.Code, k.Version, k.Citation)
}

func validLawKey(k LawKey) bool {
	return validLawCountry(k.Country) &&
		strings.HasPrefix(k.Key, k.Country+":") &&
		lawkey.DocumentKey(k.Key) &&
		!strings.Contains(k.Anchor, "~") &&
		lawkey.PlainAnchor(k.Anchor)
}

func validAccess(s string) bool {
	return s == AccessFree || s == AccessLicensed
}

func normCitation(s string) string {
	return strings.ToUpper(strings.ReplaceAll(s, " ", ""))
}

func ValidateIdentityHeader(h IdentityHeader) error {
	if h.Version != FormatVersion {
		return fmt.Errorf("unsupported identity version %d", h.Version)
	}
	if !validFrameworksRel(h.Rel) {
		return fmt.Errorf("invalid identity rel %q", h.Rel)
	}
	if h.LawBasis == nil {
		return fmt.Errorf("identity law_basis must be non-nil")
	}
	for country, rel := range h.LawBasis {
		if !validLawCountry(country) {
			return fmt.Errorf("invalid law_basis country %q", country)
		}
		if !validLawRel(rel) {
			return fmt.Errorf("invalid law_basis rel %q for %q", rel, country)
		}
	}
	return nil
}

func ValidateVersionRecord(v VersionRecord) error {
	if !validVersionKey(v.ID) {
		return fmt.Errorf("invalid version id")
	}
	if v.Name == "" || !utf8.ValidString(v.Name) {
		return fmt.Errorf("invalid version name")
	}
	if v.Publisher == "" || !utf8.ValidString(v.Publisher) {
		return fmt.Errorf("invalid version publisher")
	}
	if v.Language == "" || !utf8.ValidString(v.Language) {
		return fmt.Errorf("invalid version language")
	}
	if v.Released != nil && !validDate(*v.Released) {
		return fmt.Errorf("invalid version released date")
	}
	if v.Ordinal <= 0 {
		return fmt.Errorf("invalid version ordinal")
	}
	if !validAccess(v.Access) {
		return fmt.Errorf("invalid version access %q", v.Access)
	}
	if !utf8.ValidString(v.LicenceKind) || (v.Access == AccessFree && v.LicenceKind == "") {
		return fmt.Errorf("invalid version licence kind") //nolint:misspell // Matches design terminology.
	}
	if v.LicenceURL != nil && (*v.LicenceURL == "" || !utf8.ValidString(*v.LicenceURL)) {
		return fmt.Errorf("invalid version licence url") //nolint:misspell // Matches design terminology.
	}
	if v.Supersedes != nil && (!validVersionKey(*v.Supersedes) || *v.Supersedes == v.ID) {
		return fmt.Errorf("invalid version supersedes")
	}
	if v.Amends != nil && (!validVersionKey(*v.Amends) || *v.Amends == v.ID) {
		return fmt.Errorf("invalid version amends")
	}
	return nil
}

func ValidateControlRecord(c ControlRecord) error {
	if !validControlKey(c.ID) {
		return fmt.Errorf("invalid control id")
	}
	if c.ControlKind == "" || !utf8.ValidString(c.ControlKind) {
		return fmt.Errorf("invalid control_kind")
	}
	if c.Parent != nil {
		if !validControlKey(*c.Parent) || *c.Parent == c.ID || c.Parent.Code != c.ID.Code || c.Parent.Version != c.ID.Version {
			return fmt.Errorf("invalid control parent")
		}
	}
	if c.Ordinal <= 0 {
		return fmt.Errorf("invalid control ordinal")
	}
	if c.Status == "" || !utf8.ValidString(c.Status) {
		return fmt.Errorf("invalid control status")
	}
	if !utf8.ValidString(c.Title.Value) || c.Title.Terms != TitleTermsPending {
		return fmt.Errorf("invalid control title")
	}
	if c.Supersedes != nil && (!validControlKey(*c.Supersedes) || *c.Supersedes == c.ID) {
		return fmt.Errorf("invalid control supersedes")
	}
	if c.Amends != nil && (!validControlKey(*c.Amends) || *c.Amends == c.ID) {
		return fmt.Errorf("invalid control amends")
	}
	if c.Text != nil {
		if c.Text.Notes == nil {
			return fmt.Errorf("control text notes must be non-nil")
		}
		if c.Text.Tables == nil {
			return fmt.Errorf("control text tables must be non-nil")
		}
		if !utf8.ValidString(c.Text.TitleOriginal) || !utf8.ValidString(c.Text.Body) {
			return fmt.Errorf("invalid control text")
		}
		for _, note := range c.Text.Notes {
			if !utf8.ValidString(note) {
				return fmt.Errorf("invalid control text note")
			}
		}
		for _, table := range c.Text.Tables {
			if !utf8.ValidString(table) {
				return fmt.Errorf("invalid control text table")
			}
		}
	}
	return nil
}

func validateEdgeKey(edgeKind string, from ControlKey, to EdgeTarget, relation, source string) error {
	if !validControlKey(from) {
		return fmt.Errorf("invalid edge from key")
	}
	if source == "" || !utf8.ValidString(source) {
		return fmt.Errorf("invalid edge source")
	}
	switch edgeKind {
	case EdgeWithinVersion:
		if to.Control == nil || to.Law != nil || !validControlKey(*to.Control) {
			return fmt.Errorf("invalid within_version target")
		}
		if from.Code != to.Control.Code || from.Version != to.Control.Version {
			return fmt.Errorf("within_version target version mismatch")
		}
		if from == *to.Control || normCitation(from.Citation) == normCitation(to.Control.Citation) {
			return fmt.Errorf("within_version self-link")
		}
		switch relation {
		case "related", "moved-to", "incorporated-into":
		default:
			return fmt.Errorf("invalid within_version relation %q", relation)
		}
	case EdgeCrossVersion:
		if to.Control == nil || to.Law != nil || !validControlKey(*to.Control) {
			return fmt.Errorf("invalid cross_version target")
		}
		if from.Code == to.Control.Code && from.Version == to.Control.Version {
			return fmt.Errorf("cross_version target must differ in edition")
		}
		switch relation {
		case "equivalent", "subset", "superset", "intersects", "related":
		default:
			return fmt.Errorf("invalid cross_version relation %q", relation)
		}
	case EdgeControlLaw:
		if to.Law == nil || to.Control != nil || !validLawKey(*to.Law) {
			return fmt.Errorf("invalid control_law target")
		}
		if relation != "related" {
			return fmt.Errorf("invalid control_law relation %q", relation)
		}
		if source != SourceReviewedKnowledge {
			return fmt.Errorf("invalid control_law source %q", source)
		}
	default:
		return fmt.Errorf("unknown edge_kind %q", edgeKind)
	}
	return nil
}

func ValidateEdgeRecord(e EdgeRecord) error {
	if err := validateEdgeKey(e.EdgeKind, e.From, e.To, e.Relation, e.Source); err != nil {
		return err
	}
	if e.EdgeKind == EdgeControlLaw {
		if !e.Resolved {
			return fmt.Errorf("control_law edge must be resolved")
		}
		if e.Evidence == nil || *e.Evidence == "" {
			return fmt.Errorf("control_law edge requires evidence")
		}
	}
	if e.Evidence != nil {
		if !e.Resolved {
			return fmt.Errorf("unresolved edge must omit evidence")
		}
		if *e.Evidence == "" || !utf8.ValidString(*e.Evidence) {
			return fmt.Errorf("invalid edge evidence")
		}
	}
	return nil
}

func ValidateIdentity(id Identity) error {
	if err := ValidateIdentityHeader(id.Header); err != nil {
		return err
	}
	versions := make(map[VersionKey]string, len(id.Versions))
	for _, v := range id.Versions {
		if err := ValidateVersionRecord(v); err != nil {
			return err
		}
		if _, dup := versions[v.ID]; dup {
			return fmt.Errorf("duplicate version %s:%s", v.ID.Code, v.ID.Version)
		}
		versions[v.ID] = v.Access
	}
	controls := make(map[ControlKey]bool, len(id.Controls))
	for _, c := range id.Controls {
		if err := ValidateControlRecord(c); err != nil {
			return err
		}
		if controls[c.ID] {
			return fmt.Errorf("duplicate control %s:%s#%s", c.ID.Code, c.ID.Version, c.ID.Citation)
		}
		controls[c.ID] = true
		access, ok := versions[VersionKey{Code: c.ID.Code, Version: c.ID.Version}]
		if !ok {
			return fmt.Errorf("control references missing version %s:%s", c.ID.Code, c.ID.Version)
		}
		if access == AccessFree && c.Text == nil {
			return fmt.Errorf("free control missing text")
		}
		if access == AccessLicensed && c.Text != nil {
			return fmt.Errorf("licensed control must omit text")
		}
	}
	edges := make(map[edgeOrderKey]bool, len(id.Edges))
	for _, e := range id.Edges {
		if err := ValidateEdgeRecord(e); err != nil {
			return err
		}
		ek := makeEdgeOrderKey(e.From, e.To, e.Relation, e.Source)
		if edges[ek] {
			return fmt.Errorf("duplicate edge")
		}
		edges[ek] = true
		if e.EdgeKind == EdgeControlLaw {
			if _, ok := id.Header.LawBasis[e.To.Law.Country]; !ok {
				return fmt.Errorf("control_law edge country %q missing from law_basis", e.To.Law.Country)
			}
		} else if e.Evidence != nil {
			fromAccess, fromOK := versions[VersionKey{Code: e.From.Code, Version: e.From.Version}]
			toAccess, toOK := versions[VersionKey{Code: e.To.Control.Code, Version: e.To.Control.Version}]
			if !fromOK || fromAccess != AccessFree || !toOK || toAccess != AccessFree {
				return fmt.Errorf("non-law edge evidence requires both endpoints in release with free access")
			}
		}
	}
	return nil
}
