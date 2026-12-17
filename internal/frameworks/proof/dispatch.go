//go:build frameworksproof

package proof

import (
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
		if len(args) != 2 || !id(args[1]) {
			return verb, "usage"
		}
	case "freeze":
		if len(args) < 4 || !id(args[1]) || (len(args)-2)%2 != 0 {
			return verb, "usage"
		}
		for i := 2; i < len(args); i += 2 {
			if args[i] != "--pool" || !pool(args[i+1]) {
				return verb, "usage"
			}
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

func id(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func pool(s string) bool {
	name, rels, ok := strings.Cut(s, "=")
	if !ok || name == "" {
		return false
	}
	for _, c := range name {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	two, four, ok := strings.Cut(rels, ",")
	return ok && releaseverify.ValidFrameworksRelease(two) && releaseverify.ValidFrameworksRelease(four)
}
