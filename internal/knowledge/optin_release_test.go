package knowledge

import (
	"strings"
	"testing"
)

func TestParseOptIn_ReleaseGrammar(t *testing.T) {
	for _, tc := range []struct {
		rel   string
		valid bool
	}{
		{"20990229", false}, {"00000101", false}, {"20990101_0", false}, {"20990101_01", false},
		{"20960229", true}, {"20990101_12345678901234567890", true},
	} {
		t.Run(tc.rel, func(t *testing.T) {
			data := []byte(strings.Replace(validDecision("decision-a"), "20991118_1", tc.rel, 1))
			_, err := ParseOptIn("vn", data)
			if (err == nil) != tc.valid {
				t.Fatalf("err=%v", err)
			}
		})
	}
}
