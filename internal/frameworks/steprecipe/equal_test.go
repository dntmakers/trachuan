package steprecipe

import "testing"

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
