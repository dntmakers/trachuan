package knowledge

import "strings"

func AmbiguousAnchors(anchors []string) map[string]bool {
	suffixed := make(map[string]bool)
	for _, anchor := range anchors {
		prefix := ""
		for _, component := range strings.Split(anchor, "/") {
			if base, ok := cutSuffix(component); ok {
				suffixed[prefix+base] = true
			}
			prefix += component + "/"
		}
	}
	result := make(map[string]bool, len(anchors))
	for _, anchor := range anchors {
		prefix := ""
		for _, component := range strings.Split(anchor, "/") {
			if _, ok := cutSuffix(component); ok || suffixed[prefix+component] {
				result[anchor] = true
				break
			}
			prefix += component + "/"
		}
	}
	return result
}

func cutSuffix(component string) (string, bool) {
	i := strings.LastIndexByte(component, '~')
	if i < 0 || i == len(component)-1 {
		return "", false
	}
	for _, c := range component[i+1:] {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	return component[:i], true
}
