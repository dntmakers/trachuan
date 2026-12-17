//go:build frameworksproof

package proof

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/parse"
	"golang.org/x/text/unicode/norm"
)

func ReplayFormerRouting(in FormerRoutingInput) (FormerDiagnosticRow, error) {
	if err := formerValidateBaseTrace(in.SourceRelease, in.RequestKey, in.SourceTraceKey, in.Trace); err != nil {
		return FormerDiagnosticRow{}, err
	}
	if !utf8.ValidString(in.Query) || strings.TrimSpace(in.Query) == "" || strings.ContainsRune(in.Query, 0) {
		return FormerDiagnosticRow{}, ErrFormerReplayTrace
	}
	if err := formerValidatePool(in.Pool, in.Trace.Request.ReleaseBodyVersions, in.Trace.Request.ReleaseReducedVersions); err != nil {
		return FormerDiagnosticRow{}, err
	}
	if in.Trace.Request.WholeLookup {
		return formerLookupRow(in.SourceRelease, in.RequestKey, FormerVariantRoutingOnly, in.SourceTraceKey, in.Trace)
	}
	pinHandle := formerPin(in.Query, in.Pool, in.Trace.Request.Filters)
	order := make([]string, 0, len(in.Trace.Order)+1)
	if pinHandle != "" {
		order = append(order, pinHandle)
	}
	for _, entry := range in.Trace.Order {
		if entry.Handle == "" {
			return FormerDiagnosticRow{}, ErrFormerReplayTrace
		}
		if entry.Handle == pinHandle {
			continue
		}
		order = append(order, entry.Handle)
	}
	if pinHandle != "" {
		route, decision := "pins", "answer"
		row := FormerDiagnosticRow{
			SourceReleases:  []string{in.SourceRelease},
			Recipe:          2,
			RequestKey:      in.RequestKey,
			Variant:         FormerVariantRoutingOnly,
			SourceTraceKeys: []string{in.SourceTraceKey},
			Order:           order,
			Leader:          &FormerDiagnosticLeader{Handle: pinHandle},
			Route:           &route,
			Decision:        &decision,
		}
		if err := ValidateFormerDiagnosticRow(row); err != nil {
			return FormerDiagnosticRow{}, ErrFormerReplayTrace
		}
		return row, nil
	}
	route := "ranked"
	decision := "abstain"
	var leader *FormerDiagnosticLeader
	if len(in.Trace.Order) > 0 {
		if in.Trace.Order[0].Cosine == nil || !formerFiniteCosine(*in.Trace.Order[0].Cosine) {
			return FormerDiagnosticRow{}, ErrFormerReplayTrace
		}
		cosine := *in.Trace.Order[0].Cosine
		leader = &FormerDiagnosticLeader{Handle: in.Trace.Order[0].Handle, Cosine: &cosine}
		if cosine >= *in.Trace.Threshold {
			decision = "answer"
		}
	}
	row := FormerDiagnosticRow{
		SourceReleases:  []string{in.SourceRelease},
		Recipe:          2,
		RequestKey:      in.RequestKey,
		Variant:         FormerVariantRoutingOnly,
		SourceTraceKeys: []string{in.SourceTraceKey},
		Order:           order,
		Leader:          leader,
		Route:           &route,
		Decision:        &decision,
	}
	if err := ValidateFormerDiagnosticRow(row); err != nil {
		return FormerDiagnosticRow{}, ErrFormerReplayTrace
	}
	return row, nil
}

func formerValidatePool(pool FormerPoolIdentity, releaseBody, releaseReduced []string) error {
	if len(pool.Versions) == 0 {
		return ErrFormerReplayTrace
	}
	versionSet := make(map[string]bool, len(pool.Versions))
	for _, v := range pool.Versions {
		if v.Code == "" || v.Version == "" || v.Handle != "fw:"+v.Code+":"+v.Version || versionSet[v.Handle] {
			return ErrFormerReplayTrace
		}
		versionSet[v.Handle] = true
		seenControl := make(map[string]bool, len(v.Controls))
		for _, c := range v.Controls {
			vh, ok := formerVersionHandle(c.Handle)
			if !ok || vh != v.Handle || c.Norm == "" || seenControl[c.Handle] {
				return ErrFormerReplayTrace
			}
			seenControl[c.Handle] = true
		}
	}
	for _, list := range [][]string{releaseBody, releaseReduced} {
		for _, vh := range list {
			if !versionSet[vh] {
				return ErrFormerReplayTrace
			}
		}
	}
	return nil
}

type formerNameSpan struct {
	start, end, length int
	code               string
	alias, conflict    bool
}

func formerNameBoundary(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-'
}

func formerReferenceName(q string, versions []FormerVersionIdentity) (formerNameSpan, bool) {
	var best formerNameSpan
	left, right := len(q), 0
	consider := func(name, code string, alias bool) {
		literal := strings.ToUpper(norm.NFC.String(name))
		length := utf8.RuneCountInString(literal)
		if length == 0 {
			return
		}
		for from := 0; from < len(q); {
			index := strings.Index(q[from:], literal)
			if index < 0 {
				break
			}
			start := from + index
			end := start + len(literal)
			from = start + 1
			before, _ := utf8.DecodeLastRuneInString(q[:start])
			after, _ := utf8.DecodeRuneInString(q[end:])
			if !formerNameBoundary(before) || !formerNameBoundary(after) {
				continue
			}
			left, right = min(left, start), max(right, end)
			if length > best.length || length == best.length && best.alias && !alias {
				best = formerNameSpan{start: start, end: end, length: length, code: code, alias: alias}
			} else if start == best.start && end == best.end && best.alias == alias && best.code != code {
				best.conflict = true
			}
		}
	}
	for _, v := range versions {
		consider(v.Code, v.Code, false)
		for _, name := range v.Aliases {
			consider(name, v.Code, true)
		}
	}
	return best, best.length > 0 && !best.conflict && best.start == left && best.end == right
}

func formerReferenceToken(q string) (string, string) {
	if !strings.HasPrefix(q, " ") {
		return "", ""
	}
	q = strings.TrimLeft(q, " ")
	start := 0
	for {
		size := strings.IndexFunc(q[start:], unicode.IsSpace)
		if size < 0 {
			return q, ""
		}
		end := start + size
		if size == 0 || q[end] != ' ' {
			return q[:end], q[end:]
		}
		rest := strings.TrimLeft(q[end:], " ")
		next, _ := utf8.DecodeRuneInString(rest)
		if len(rest) == 0 || unicode.IsSpace(next) {
			return q[:end], rest
		}
		last := rune(q[end-1])
		if last == '.' && size > 1 && unicode.IsLetter(next) {
			return q[:end], rest
		}
		if !strings.ContainsRune(".-/(", last) && !strings.ContainsRune(".-/()", next) {
			return q[:end], rest
		}
		start = len(q) - len(rest)
	}
}

func formerPin(query string, pool FormerPoolIdentity, filters map[string][]string) string {
	q := strings.ToUpper(norm.NFC.String(query))
	name, ok := formerReferenceName(q, pool.Versions)
	if !ok {
		return ""
	}
	token, rest := formerReferenceToken(q[name.end:])
	if !strings.ContainsAny(token, "0123456789") {
		return ""
	}
	validator := businesskey.New()
	resolve := func(text string) (string, bool) {
		normalized := strings.ReplaceAll(text, " ", "")
		best := ""
		found := false
		for _, v := range pool.Versions {
			if v.Code != name.code || !formerValidCitation(validator, v, text, normalized) {
				continue
			}
			allowed := formerVersionAllowed(v, filters)
			for _, c := range v.Controls {
				if c.Norm != normalized {
					continue
				}
				found = true
				if allowed && best == "" {
					best = c.Handle
				}
			}
		}
		return best, found
	}
	if match, found := resolve(token); found {
		return match
	}
	suffix := token[len(token)-1]
	if !strings.ContainsRune(".,:;!?", rune(suffix)) {
		return ""
	}
	if suffix == '.' && strings.IndexFunc(q[:name.start], unicode.IsLetter) < 0 && strings.IndexFunc(rest, unicode.IsLetter) < 0 {
		return ""
	}
	match, _ := resolve(token[:len(token)-1])
	return match
}

func formerValidCitation(validator businesskey.Validator, v FormerVersionIdentity, citation, normalized string) bool {
	if v.CISBenchmark {
		return parse.ValidCISBenchmarkCitation(normalized)
	}
	return validator.Valid(v.Code, v.Version, citation)
}

func formerVersionAllowed(v FormerVersionIdentity, filters map[string][]string) bool {
	if f := filters["frameworks"]; len(f) > 0 && !slices.Contains(f, v.Code) {
		return false
	}
	if f := filters["versions"]; len(f) > 0 && !slices.Contains(f, v.Handle) {
		return false
	}
	return true
}
