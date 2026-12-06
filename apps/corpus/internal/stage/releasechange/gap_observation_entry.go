package releasechange

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"danny.vn/trachuan/internal/lawkey"
)

var observationID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,63}$`)
var observationHash = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func observationTuple(value any, size int) ([]any, error) {
	v, ok := value.([]any)
	if !ok || len(v) != size {
		return nil, fmt.Errorf("invalid observation tuple")
	}
	return v, nil
}

func observationString(value any) (string, error) {
	v, ok := value.(string)
	if !ok || !utf8.ValidString(v) {
		return "", fmt.Errorf("invalid observation string")
	}
	return v, nil
}

func observationDigest(value any) error {
	v, err := observationString(value)
	if err != nil || !observationHash.MatchString(v) {
		return fmt.Errorf("invalid observation hash")
	}
	return nil
}

func observationDocumentKey(value string) bool {
	return utf8.ValidString(value) && strings.HasPrefix(value, "vn:") && len(value) > len("vn:") && !strings.ContainsFunc(value, unicode.IsSpace)
}

func observationAnchor(value any, written bool) error {
	v, err := observationString(value)
	if err != nil || !lawkey.PlainAnchor(v) || written && strings.Contains(v, "~") {
		return fmt.Errorf("invalid observation anchor")
	}
	return nil
}

func observationDependency(value any) error {
	v, err := observationTuple(value, 5)
	if err != nil {
		return err
	}
	for _, i := range []int{0, 1} {
		if _, err = observationString(v[i]); err != nil {
			return err
		}
	}
	for _, i := range []int{2, 3} {
		if err = observationDigest(v[i]); err != nil {
			return err
		}
	}
	ancestors, ok := v[4].([]any)
	if !ok {
		return fmt.Errorf("invalid dependency ancestors")
	}
	for _, item := range ancestors {
		a, e := observationTuple(item, 2)
		if e != nil {
			return e
		}
		if e = observationAnchor(a[0], true); e != nil {
			return e
		}
		if e = observationDigest(a[1]); e != nil {
			return e
		}
	}
	return nil
}

func observationReview(value any) error {
	v, err := observationTuple(value, 6)
	if err != nil {
		return err
	}
	day, err := observationString(v[0])
	if err != nil || len(day) != 10 {
		return fmt.Errorf("invalid review date")
	}
	if _, err = time.Parse("2006-01-02", day); err != nil {
		return fmt.Errorf("invalid review date: %w", err)
	}
	role, err := observationString(v[1])
	if err != nil || !slices.Contains([]string{"owner", "coordinator", "primary"}, role) {
		return fmt.Errorf("invalid review role")
	}
	method, err := observationString(v[2])
	if err != nil {
		return err
	}
	switch method {
	case "human":
		if v[3] != nil || v[4] != nil || v[5] != nil {
			return fmt.Errorf("invalid human review")
		}
	case "model-adjudicated":
		batch, ok := v[3].(string)
		read, readOK := v[4].(int64)
		total, totalOK := v[5].(int64)
		if !ok || !observationID.MatchString(batch) || !readOK || !totalOK || read < 1 || read > total || read < total/10 || (read == total/10 && total%10 != 0) {
			return fmt.Errorf("invalid model review")
		}
	default:
		return fmt.Errorf("invalid review method")
	}
	return nil
}

func observationEntry(value any) ([]any, error) {
	v, err := observationTuple(value, 12)
	if err != nil {
		return nil, err
	}
	id, ok := v[0].(string)
	if !ok || !observationID.MatchString(id) {
		return nil, fmt.Errorf("invalid entry id")
	}
	kind, ok := v[1].(string)
	if !ok || (kind != "relation" && kind != "provision_effect") {
		return nil, fmt.Errorf("invalid entry kind")
	}
	target, targetOK := v[2].(string)
	acting, actingOK := v[4].(string)
	if !targetOK || !actingOK || !observationDocumentKey(target) || !observationDocumentKey(acting) || target == acting {
		return nil, fmt.Errorf("invalid entry keys")
	}
	if err = observationAnchor(v[5], true); err != nil {
		return nil, err
	}
	relation, ok := v[6].(string)
	if !ok {
		return nil, fmt.Errorf("invalid relation kind")
	}
	effects := []string{"repeals", "amends_supplements", "replaces", "suspends"}
	if kind == "relation" {
		if v[3] != nil || !slices.Contains(append(slices.Clone(effects), "implements", "guided_by", "legal_basis", "cites", "references"), relation) {
			return nil, fmt.Errorf("invalid relation entry")
		}
		d, e := observationTuple(v[10], 1)
		if e != nil {
			return nil, e
		}
		if _, e = observationString(d[0]); e != nil {
			return nil, e
		}
	} else {
		if err = observationAnchor(v[3], true); err != nil {
			return nil, err
		}
		if !slices.Contains(effects, relation) {
			return nil, fmt.Errorf("invalid effect relation")
		}
		if err = observationDependency(v[10]); err != nil {
			return nil, err
		}
	}
	quote, err := observationString(v[7])
	if err != nil || utf8.RuneCountInString(quote) < 10 || utf8.RuneCountInString(quote) > 200 {
		return nil, fmt.Errorf("invalid entry quote")
	}
	contract, ok := v[8].(int64)
	if !ok || contract < 1 {
		return nil, fmt.Errorf("invalid dependency contract")
	}
	if err = observationDependency(v[9]); err != nil {
		return nil, err
	}
	if err = observationReview(v[11]); err != nil {
		return nil, err
	}
	return v, nil
}
