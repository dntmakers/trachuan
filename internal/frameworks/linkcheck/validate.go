package linkcheck

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/lawkey"
)

var (
	countryPattern   = regexp.MustCompile(`^[a-z]{2}$`)
	entryIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,63}$`)
	hashPattern      = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	validTextSources = []string{"source_tree", "html_transcription", "pdf_text", "ocr", "none"}
)

type targetKey struct {
	documentKey string
	anchor      string
}

func validCountry(country string) bool {
	return countryPattern.MatchString(country)
}

func validDocumentKey(country, key string) bool {
	prefix := country + ":"
	if !strings.HasPrefix(key, prefix) || len(key) <= len(prefix) || !utf8.ValidString(key) || strings.ContainsAny(key, "#/?\\") {
		return false
	}
	for _, r := range key {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validPlainAnchor(anchor string) bool {
	return anchor != "" && !strings.Contains(anchor, "~") && lawkey.PlainAnchor(anchor)
}

func validQuote(quote string) bool {
	if !utf8.ValidString(quote) || strings.ContainsRune(quote, 0) {
		return false
	}
	n := utf8.RuneCountInString(quote)
	return n >= 10 && n <= 200
}

func validateLink(country string, link knowledge.ControlLawLink) error {
	if !entryIDPattern.MatchString(link.ID) {
		return fmt.Errorf("invalid entry id")
	}
	if !controlKeyValidator.Valid(link.Control.Code, link.Control.Version, link.Control.Citation) {
		return fmt.Errorf("%s: invalid control identity", link.ID)
	}
	if !validDocumentKey(country, link.TargetKey) {
		return fmt.Errorf("%s: invalid law document key for country %s", link.ID, country)
	}
	if !validPlainAnchor(link.TargetAnchor) {
		return fmt.Errorf("%s: invalid target anchor", link.ID)
	}
	if link.RelationKind != "related" {
		return fmt.Errorf("%s: invalid relation kind", link.ID)
	}
	if !validQuote(link.Quote) {
		return fmt.Errorf("%s: invalid quote length or encoding", link.ID)
	}
	if link.Contract <= 0 {
		return fmt.Errorf("%s: contract version must be positive", link.ID)
	}
	if !utf8.ValidString(link.TargetDepends.NumberNorm) || strings.ContainsRune(link.TargetDepends.NumberNorm, 0) {
		return fmt.Errorf("%s: invalid number_norm", link.ID)
	}
	if !slices.Contains(validTextSources, link.TargetDepends.TextSource) {
		return fmt.Errorf("%s: invalid text_source", link.ID)
	}
	if !hashPattern.MatchString(link.TargetDepends.TextSHA256) || !hashPattern.MatchString(link.TargetDepends.HeadingSHA256) {
		return fmt.Errorf("%s: invalid provision dependency hash", link.ID)
	}
	for _, anc := range link.TargetDepends.Ancestors {
		if !validPlainAnchor(anc.Anchor) || !hashPattern.MatchString(anc.HeadingSHA256) {
			return fmt.Errorf("%s: invalid ancestor dependency", link.ID)
		}
	}
	if !hashPattern.MatchString(link.TargetOwnSHA256) || !hashPattern.MatchString(link.ControlSHA256) {
		return fmt.Errorf("%s: invalid dependency hash", link.ID)
	}
	return nil
}

func indexProjection(country string, proj lawinput.Projection) (map[targetKey]lawinput.ProjectedTarget, error) {
	if err := lawinput.ValidateProjection(proj); err != nil {
		return nil, fmt.Errorf("law projection for %s: %w", country, err)
	}
	targets := make(map[targetKey]lawinput.ProjectedTarget, len(proj.Targets))
	for _, t := range proj.Targets {
		if !validDocumentKey(country, t.DocumentKey) {
			return nil, fmt.Errorf("projected target has invalid document key for country %s", country)
		}
		targets[targetKey{documentKey: t.DocumentKey, anchor: t.Anchor}] = t
	}
	return targets, nil
}
