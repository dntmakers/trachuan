package lawinput

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Selection struct {
	Country string
	Rel     string
	Dir     string
}

var releasePattern = regexp.MustCompile(`^[0-9]{8}(?:_[1-9][0-9]*)?$`)

func validCountry(country string) bool {
	return country == "vn"
}

func validRelease(rel string) bool {
	if !releasePattern.MatchString(rel) || strings.HasPrefix(rel, "0000") {
		return false
	}
	_, err := time.Parse("20060102", rel[:8])
	return err == nil
}

func validInputDirPath(dir string) bool {
	return dir != "" && !strings.ContainsRune(dir, 0) && filepath.IsAbs(dir) && filepath.Clean(dir) == dir && dir != "/"
}

func ParseSelection(raw string) (Selection, error) {
	head, dir, ok := strings.Cut(raw, "=")
	if !ok {
		return Selection{}, fmt.Errorf("invalid law release selection: missing '='")
	}
	country, rel, ok := strings.Cut(head, "/")
	if !ok {
		return Selection{}, fmt.Errorf("invalid law release selection: missing '/'")
	}
	if !validCountry(country) {
		return Selection{}, fmt.Errorf("unsupported law release country %q", country)
	}
	if !validRelease(rel) {
		return Selection{}, fmt.Errorf("invalid law release name %q", rel)
	}
	if !validInputDirPath(dir) {
		return Selection{}, fmt.Errorf("law release directory must be a clean absolute path")
	}
	return Selection{Country: country, Rel: rel, Dir: dir}, nil
}

func ParseSelections(raw []string) ([]Selection, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]Selection, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		sel, err := ParseSelection(item)
		if err != nil {
			return nil, err
		}
		if seen[sel.Country] {
			return nil, fmt.Errorf("duplicate law release selection for country %q", sel.Country)
		}
		seen[sel.Country] = true
		out = append(out, sel)
	}
	slices.SortFunc(out, func(a, b Selection) int {
		return strings.Compare(a.Country, b.Country)
	})
	return out, nil
}
