package steprecipe

import (
	"strings"
	"testing"
)

func TestEqualJSON_MantissaLimit(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{strings.Repeat("9", 400), true}, {strings.Repeat("9", 401), false},
		{strings.Repeat("9", 4301), false}, {"0." + strings.Repeat("0", 400), false},
		{"0." + strings.Repeat("0", 399), true},
	} {
		if got := EqualJSON([]byte(tc.value), []byte(tc.value)); got != tc.want {
			t.Errorf("mantissa length %d: got %t, want %t", len(tc.value), got, tc.want)
		}
	}
}

func TestEqualJSON_NumberAdmissibility(t *testing.T) {
	for _, tc := range []struct {
		left, right string
		want        bool
	}{
		{`0e400`, `0`, true}, {`0e-400`, `-0.0`, true}, {`1e400`, `1e400`, true},
		{`0e401`, `0e401`, false}, {`0e-401`, `0`, false}, {`1e401`, `1e401`, false},
		{`0e999999999999999999`, `0`, false}, {`0e9999999999999999999`, `0e9999999999999999999`, false},
		{`1e1000001`, `1e1000001`, false}, {`1`, `1.0`, true}, {`-0`, `0.0`, true},
		{`[0,1e401]`, `[0,1e401]`, false}, {`0`, `0e401`, false},
	} {
		if got := EqualJSON([]byte(tc.left), []byte(tc.right)); got != tc.want {
			t.Errorf("EqualJSON(%s,%s) = %t, want %t", tc.left, tc.right, got, tc.want)
		}
	}
}

func TestEqualJSON_ExactDecimals(t *testing.T) {
	const a = `{"threshold":0.25,"weights":[1,0.5]}`
	for _, tc := range []struct {
		b    string
		same bool
	}{
		{`{"weights":[1.00,5e-1],"threshold":0.2500000}`, true},
		{`{"threshold":0.25000000000000001,"weights":[1,0.5]}`, false},
		{`{"threshold":0.25,"weights":[1,0.50000000000000001]}`, false},
		{`{"threshold":"0.25","weights":[1,0.5]}`, false},
		{`{"threshold":0.25,"threshold":0.25,"weights":[1,0.5]}`, false},
		{`{"threshold":0.25,"weights":[1,0.5]} null`, false},
	} {
		if EqualJSON([]byte(a), []byte(tc.b)) != tc.same {
			t.Fatalf("unexpected equality for %s", tc.b)
		}
	}
}
