package releasechanges

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var historicalReleasePattern = regexp.MustCompile(`^[0-9]{8}(?:_[1-9][0-9]*)?$`)

func HistoricalReleaseParts(value string) (string, string, error) {
	if !historicalReleasePattern.MatchString(value) || value[:4] == "0000" {
		return "", "", fmt.Errorf("invalid finding release")
	}
	day, suffix, _ := strings.Cut(value, "_")
	if _, err := time.Parse("20060102", day); err != nil {
		return "", "", fmt.Errorf("invalid finding release: %w", err)
	}
	return day, suffix, nil
}
