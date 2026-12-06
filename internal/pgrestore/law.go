package pgrestore

import (
	"fmt"
	"regexp"
	"strings"
)

func FilterLaw(text string, extensions map[string]string) (string, error) {
	allowed := []string{"SCHEMA ", "TABLE ", "TABLE DATA ", "SEQUENCE ", "SEQUENCE SET ", "SEQUENCE OWNED BY ", "DEFAULT ", "CONSTRAINT ", "FK CONSTRAINT ", "INDEX ", "INDEX ATTACH ", "STATISTICS ", "ENCODING ", "STDSTRINGS ", "SEARCHPATH "}
	linePattern := regexp.MustCompile(`^[0-9]+; [0-9]+ [0-9]+ (.+)$`)
	var kept []string
	seen := make(map[string]bool, len(extensions))
	lines := strings.FieldsFunc(text, func(r rune) bool {
		return r == '\n' || r == '\r' || r == '\v' || r == '\f' || (r >= 0x1c && r <= 0x1e) || r == 0x85 || r == 0x2028 || r == 0x2029
	})
	for _, line := range lines {
		if strings.HasPrefix(line, ";") {
			continue
		}
		match := linePattern.FindStringSubmatch(line)
		if match == nil {
			return "", fmt.Errorf("invalid dump TOC")
		}
		entry := match[1]
		if strings.HasPrefix(entry, "EXTENSION ") {
			parts := strings.Fields(entry)
			if len(parts) < 3 || parts[1] != "-" || extensions[parts[2]] == "" || seen[parts[2]] {
				return "", fmt.Errorf("unlisted or duplicate dump extension")
			}
			seen[parts[2]] = true
		} else if strings.HasPrefix(entry, "COMMENT - EXTENSION ") {
			parts := strings.Fields(entry)
			if len(parts) < 4 || extensions[parts[3]] == "" {
				return "", fmt.Errorf("unlisted extension comment")
			}
		} else if strings.HasPrefix(entry, "DATABASE - ") || strings.HasPrefix(entry, "DATABASE PROPERTIES - ") {
			continue
		} else {
			valid := false
			for _, prefix := range allowed {
				if strings.HasPrefix(entry, prefix) {
					valid = true
					break
				}
			}
			if !valid || strings.HasPrefix(entry, "DEFAULT ACL ") || strings.Contains(entry, " EXTENSION ") {
				return "", fmt.Errorf("unsafe dump TOC object")
			}
			kept = append(kept, line)
		}
	}
	if len(seen) != len(extensions) {
		return "", fmt.Errorf("missing dump extensions")
	}
	return strings.Join(kept, "\n") + "\n", nil
}
