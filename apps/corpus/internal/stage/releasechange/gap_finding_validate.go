package releasechange

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/internal/lawkey"
)

var vReportID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
var vReportHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validSubjectText(value string) bool {
	return value != "" && utf8.ValidString(value) && !strings.ContainsFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

func validateReviewFinding(f Finding, spec detector.Detector, rel string, schema int) error {
	if !validFindingHash(f.Key) || !validFindingHash(f.Fingerprint) || f.Detector != spec.ID || f.Subject.Type != spec.Subject {
		return fmt.Errorf("invalid finding identity")
	}
	if err := f.Subject.Validate(); err != nil {
		return err
	}
	for _, field := range f.Subject.Fields {
		if !validSubjectText(field) {
			return fmt.Errorf("invalid finding subject field")
		}
	}
	fields := f.Subject.Fields
	switch f.Subject.Type {
	case detector.SubjectStageItem:
		if fields[0] != "build" || !lawkey.DocumentKey(fields[1]) {
			return fmt.Errorf("invalid migrated subject")
		}
	case detector.SubjectDocument, detector.SubjectClaim, detector.SubjectCheckItem:
		if !lawkey.DocumentKey(fields[0]) {
			return fmt.Errorf("invalid finding document key")
		}
	case detector.SubjectRelation:
		kinds := []string{"repeals", "implements", "legal_basis", "cites", "suspends", "consolidates", "guided_by", "amends_supplements", "replaces", "references", "unknown"}
		if !lawkey.DocumentKey(fields[0]) || !lawkey.DocumentKey(fields[1]) || !slices.Contains(kinds, fields[2]) {
			return fmt.Errorf("invalid finding relation subject")
		}
	case detector.SubjectReport:
		if !slices.Contains([]string{"issue_report", "sc365", "eval"}, fields[0]) {
			return fmt.Errorf("invalid report origin")
		}
		if fields[0] == "issue_report" && !vReportHash.MatchString(fields[1]) || fields[0] != "issue_report" && !vReportID.MatchString(fields[1]) {
			return fmt.Errorf("invalid report identity")
		}
	}
	if f.Subject.Type == detector.SubjectClaim && (!lawkey.PlainAnchor(fields[1]) || !boundedSubjectOrdinal(fields[2], 0)) {
		return fmt.Errorf("invalid claim subject")
	}
	if f.Subject.Type == detector.SubjectCheckItem && (!slices.Contains([]string{"document_number", "article_label"}, fields[1]) || !boundedSubjectOrdinal(fields[2], 1) || !boundedSubjectOrdinal(fields[3], 1)) {
		return fmt.Errorf("invalid check item subject")
	}
	if !utf8.ValidString(f.Discriminator) {
		return fmt.Errorf("invalid finding discriminator")
	}
	switch f.Detector {
	case detector.ExternalReport:
		if f.Discriminator != "none" {
			return fmt.Errorf("invalid report discriminator")
		}
	case "knowledge_stale":
		if f.Discriminator == "" || strings.ContainsRune(f.Discriminator, 0) {
			return fmt.Errorf("invalid gap discriminator")
		}
	case detector.RawFieldNotNormalized:
		if f.Discriminator != "number" && f.Discriminator != "title" {
			return fmt.Errorf("invalid field discriminator")
		}
	default:
		if f.Discriminator != "" {
			return fmt.Errorf("invalid finding discriminator")
		}
	}
	key, err := hashIdentity([]any{f.Detector, f.Subject.Type, f.Subject.Fields, f.Discriminator})
	if err != nil || key != f.Key {
		return fmt.Errorf("finding key differs from identity")
	}
	semantics := 1
	if f.Detector == "knowledge_stale" && schema == 3 {
		semantics = 2
	}
	if f.Semantics != semantics || f.Detector == "knowledge_stale" && f.Carried {
		return fmt.Errorf("invalid finding semantics or carry")
	}
	allowed := f.Severity == spec.Severity
	if f.Detector == detector.UnmatchedOperativeClaim && (schema == 2 || !f.Carried) {
		allowed = f.Severity == detector.Review || f.Severity == detector.Info
	}
	if !allowed || (f.Status != "open" && f.Status != "accepted") || f.Severity == detector.Blocking && f.Status == "open" {
		return fmt.Errorf("invalid finding status or severity")
	}
	order, err := compareFindingReleases(f.FirstRel, rel)
	if err != nil || order > 0 {
		return fmt.Errorf("invalid finding occurrence")
	}
	return nil
}
