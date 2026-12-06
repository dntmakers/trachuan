package fetch

import "testing"

func TestComponentStringArray_StrictValues(t *testing.T) {
	for _, tc := range []struct {
		name, data                string
		allowEmpty, sorted, valid bool
	}{
		{"empty array", `[]`, false, true, true},
		{"sorted kinds", `["a","b"]`, false, true, true},
		{"null array", `null`, false, true, false},
		{"null kind", `[null]`, false, true, false},
		{"empty kind", `[""]`, false, true, false},
		{"duplicate kind", `["a","a"]`, false, true, false},
		{"unsorted kinds", `["b","a"]`, false, true, false},
		{"empty cell", `["","x"]`, true, false, true},
		{"null cell", `[null,"x"]`, true, false, false},
		{"numeric cell", `[1]`, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := componentStringArray([]byte(tc.data), tc.allowEmpty, tc.sorted)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v err=%v", tc.valid, err)
			}
		})
	}
}
