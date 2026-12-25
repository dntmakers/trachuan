package registry

import "testing"

func TestValidCodeAndVersion_MatchRegistryIdentity(t *testing.T) {
	for _, tc := range []struct {
		value         string
		code, version bool
	}{
		{"unknown", true, true},
		{"fw-alpha", true, true},
		{"v3.2.1", false, true},
		{"5", false, true},
		{"2022-amd1-2024", false, true},
		{"", false, false},
		{"-h", false, false},
		{"--help", false, false},
		{"Fw", false, false},
		{"fw alpha", false, false},
		{"fw\n", false, false},
	} {
		if got := ValidCode(tc.value); got != tc.code {
			t.Errorf("ValidCode(%q) = %t; want %t", tc.value, got, tc.code)
		}
		if got := ValidVersion(tc.value); got != tc.version {
			t.Errorf("ValidVersion(%q) = %t; want %t", tc.value, got, tc.version)
		}
	}
}
