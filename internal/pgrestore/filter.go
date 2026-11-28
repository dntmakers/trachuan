package pgrestore

import (
	"fmt"
	"strings"
)

func FilterList(list string, functions map[string]bool) (string, error) {
	var result strings.Builder
	for _, line := range strings.SplitAfter(list, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") {
			result.WriteString(line)
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 4 || !strings.HasSuffix(fields[0], ";") {
			return "", fmt.Errorf("invalid restore list entry")
		}
		switch fields[3] {
		case "EXTENSION":
			if len(fields) < 6 || (fields[5] != "vector" && fields[5] != "ltree") {
				return "", fmt.Errorf("unexpected extension in restore list")
			}
			continue
		case "FUNCTION":
			if len(fields) != 7 || fields[4] != "public" || !functions[fields[5]] {
				return "", fmt.Errorf("function in restore list")
			}
		case "PROCEDURE":
			return "", fmt.Errorf("function in restore list")
		case "EVENT":
			if len(fields) > 4 && fields[4] == "TRIGGER" {
				return "", fmt.Errorf("event trigger in restore list")
			}
		}
		result.WriteString(line)
	}
	return result.String(), nil
}
