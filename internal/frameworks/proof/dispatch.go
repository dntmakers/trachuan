//go:build frameworksproof

package proof

import (
	"errors"
	"strings"

	"danny.vn/trachuan/internal/frameworks/lawinput"
	"danny.vn/trachuan/internal/releaseverify"
)

func Reason(args []string) (string, string) {
	if len(args) == 0 {
		return "unknown", "usage"
	}
	verb := args[0]
	switch verb {
	case "run", "holdout", "check":
		if len(args) != 2 || !validID(args[1]) {
			return verb, "usage"
		}
	case "freeze":
		if _, _, err := ParseFreezeArgs(args[1:]); err != nil {
			return verb, "usage"
		}
	case "snapshot":
		if len(args) < 2 || !releaseverify.ValidFrameworksRelease(args[1]) {
			return verb, "usage"
		}
		trial := false
		var laws []string
		for i := 2; i < len(args); i++ {
			switch args[i] {
			case "--trial-retrieval-4":
				if trial {
					return verb, "usage"
				}
				trial = true
			case "--law-release":
				i++
				if i == len(args) || args[i] == "" || strings.HasPrefix(args[i], "-") {
					return verb, "usage"
				}
				laws = append(laws, args[i])
			default:
				return verb, "usage"
			}
		}
		if _, err := lawinput.ParseSelections(laws); err != nil {
			return verb, "usage"
		}
	default:
		return "unknown", "usage"
	}
	return verb, "internal"
}

func ParseFreezeArgs(args []string) (string, []Pool, error) {
	if len(args) < 3 || !validID(args[0]) || (len(args)-1)%2 != 0 {
		return "", nil, fail(CodeUsage, errors.New("invalid freeze arguments"))
	}
	pools := make([]Pool, 0, (len(args)-1)/2)
	for i := 1; i < len(args); i += 2 {
		if args[i] != "--pool" {
			return "", nil, fail(CodeUsage, errors.New("invalid freeze flag"))
		}
		p, ok := parsePool(args[i+1])
		if !ok {
			return "", nil, fail(CodeUsage, errors.New("invalid pool selection"))
		}
		pools = append(pools, p)
	}
	return args[0], pools, nil
}

func parsePool(s string) (Pool, bool) {
	name, rels, ok := strings.Cut(s, "=")
	if !ok || !validPoolName(name) {
		return Pool{}, false
	}
	two, four, ok := strings.Cut(rels, ",")
	if !ok || !releaseverify.ValidFrameworksRelease(two) || !releaseverify.ValidFrameworksRelease(four) {
		return Pool{}, false
	}
	return Pool{Name: name, Baseline: two, Trial: four}, true
}

func validPoolName(name string) bool {
	if name == "" {
		return false
	}
	for _, c := range name {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}
