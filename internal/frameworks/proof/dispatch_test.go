//go:build frameworksproof

package proof

import "testing"

func TestReason_RecognizesCommands(t *testing.T) {
	for _, args := range [][]string{
		{"snapshot", "20990101"},
		{"freeze", "0123456789abcdef0123456789abcdef", "--pool", "base=20990101,20990102"},
		{"run", "0123456789abcdef0123456789abcdef"},
		{"holdout", "0123456789abcdef0123456789abcdef"},
		{"check", "0123456789abcdef0123456789abcdef"},
	} {
		verb, reason := Reason(args)
		if verb != args[0] || reason != "internal" {
			t.Errorf("Reason(%q) = %s, %s", args, verb, reason)
		}
	}
}

func TestReason_RejectsMalformedSelections(t *testing.T) {
	for _, args := range [][]string{
		{"snapshot", "20990101", "--law-release", "invalid"},
	} {
		_, reason := Reason(args)
		if reason != "usage" {
			t.Errorf("Reason(%q) = %s, want usage", args, reason)
		}
	}
}
