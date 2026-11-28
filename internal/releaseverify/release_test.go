package releaseverify

import "testing"

func TestRelease_NameGrammar(t *testing.T) {
	cases := []struct {
		name  string
		valid bool
	}{
		{"00010101", true}, {"20000229", true}, {"99991231_1", true},
		{"00000101", false}, {"19000229", false}, {"20990230", false}, {"20990101_0", false}, {"20990101_01", false}, {"20990101_", false}, {"20990101_-1", false}, {"20990101_1_2", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := release(tc.name); got != tc.valid {
				t.Fatalf("got %t, want %t", got, tc.valid)
			}
		})
	}
}
