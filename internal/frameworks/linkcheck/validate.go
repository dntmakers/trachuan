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
	"danny.vn/trachuan/internal/lawreview"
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
	if proj.Version != lawinput.ProjectionVersion {
		return nil, fmt.Errorf("law projection for %s has unsupported version %d", country, proj.Version)
	}
	targets := make(map[targetKey]lawinput.ProjectedTarget, len(proj.Targets))
	docs := make(map[string]lawinput.ProjectedDocument, len(proj.Targets))
	for _, t := range proj.Targets {
		if err := validateProjectedTarget(country, t); err != nil {
			return nil, err
		}
		tk := targetKey{documentKey: t.DocumentKey, anchor: t.Anchor}
		if _, exists := targets[tk]; exists {
			return nil, fmt.Errorf("duplicate projected target %s#%s", t.DocumentKey, t.Anchor)
		}
		if prev, ok := docs[t.DocumentKey]; ok {
			if !sameProjectedDocument(prev, t.Document) {
				return nil, fmt.Errorf("inconsistent projected document facts for %s", t.DocumentKey)
			}
		} else {
			docs[t.DocumentKey] = t.Document
		}
		targets[tk] = t
	}
	return targets, nil
}

func validateProjectedTarget(country string, t lawinput.ProjectedTarget) error {
	if !validDocumentKey(country, t.DocumentKey) {
		return fmt.Errorf("projected target has invalid document key for country %s", country)
	}
	if t.Anchor == "" || !utf8.ValidString(t.Anchor) || strings.ContainsRune(t.Anchor, 0) {
		return fmt.Errorf("projected target %s has invalid anchor", t.DocumentKey)
	}
	if !t.Document.Present && t.Present {
		return fmt.Errorf("projected target %s#%s present in absent document", t.DocumentKey, t.Anchor)
	}
	if !t.Document.Present {
		if t.Document.NumberNorm != "" || t.Document.TextSource != "" || t.Document.TextComplete || t.Document.BaselineServed {
			return fmt.Errorf("projected target %s#%s has non-empty absent document fields", t.DocumentKey, t.Anchor)
		}
	}
	if !t.Present {
		if t.Text != "" || t.Heading != "" || len(t.Ancestors) != 0 || t.TargetAmbiguous || t.AnchorAmbiguous || t.OwnText != "" || t.OwnTextAmbiguous {
			return fmt.Errorf("projected target %s#%s has non-empty absent target fields", t.DocumentKey, t.Anchor)
		}
		return nil
	}
	if !utf8.ValidString(t.Text) || !utf8.ValidString(t.Heading) || !utf8.ValidString(t.OwnText) {
		return fmt.Errorf("projected target %s#%s has invalid UTF-8", t.DocumentKey, t.Anchor)
	}
	if lawreview.AnchorHasSuffix(t.Anchor) && !t.TargetAmbiguous {
		return fmt.Errorf("projected target %s#%s missing ambiguity flag", t.DocumentKey, t.Anchor)
	}
	anyAmbiguous := t.TargetAmbiguous
	seenAncestors := make(map[string]bool, len(t.Ancestors)+1)
	for _, a := range t.Ancestors {
		if a.Anchor == "" || !utf8.ValidString(a.Anchor) || strings.ContainsRune(a.Anchor, 0) || !utf8.ValidString(a.Heading) {
			return fmt.Errorf("projected target %s#%s has invalid ancestor", t.DocumentKey, t.Anchor)
		}
		if seenAncestors[a.Anchor] || a.Anchor == t.Anchor {
			return fmt.Errorf("projected target %s#%s has duplicate ancestor", t.DocumentKey, t.Anchor)
		}
		seenAncestors[a.Anchor] = true
		if lawreview.AnchorHasSuffix(a.Anchor) && !a.Ambiguous {
			return fmt.Errorf("projected target %s#%s ancestor missing ambiguity flag", t.DocumentKey, t.Anchor)
		}
		if a.Ambiguous {
			anyAmbiguous = true
		}
	}
	if t.AnchorAmbiguous != anyAmbiguous {
		return fmt.Errorf("projected target %s#%s has contradictory anchor ambiguity flags", t.DocumentKey, t.Anchor)
	}
	return nil
}

func sameProjectedDocument(a, b lawinput.ProjectedDocument) bool {
	return a.Present == b.Present &&
		a.NumberNorm == b.NumberNorm &&
		a.TextSource == b.TextSource &&
		a.TextComplete == b.TextComplete &&
		a.BaselineServed == b.BaselineServed &&
		a.StatusClass == b.StatusClass &&
		a.StatusBasis == b.StatusBasis &&
		a.IsCurrent == b.IsCurrent &&
		a.ValidityConflict == b.ValidityConflict &&
		sameOptionalString(a.EffectiveFrom, b.EffectiveFrom) &&
		sameOptionalString(a.EffectiveTo, b.EffectiveTo)
}

func sameOptionalString(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
