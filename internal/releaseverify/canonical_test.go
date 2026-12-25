package releaseverify

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestReadValue_GeneralJSONBounds(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		accept    bool
	}{
		{"integer-4300", strings.Repeat("9", 4300), true},
		{"integer-4301", strings.Repeat("9", 4301), false},
		{"depth-900", strings.Repeat("[", 900) + "1" + strings.Repeat("]", 900), true},
		{"depth-901", strings.Repeat("[", 901) + "1" + strings.Repeat("]", 901), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := json.NewDecoder(strings.NewReader(tc.raw))
			d.UseNumber()
			_, err := readValue(d)
			if (err == nil) != tc.accept {
				t.Fatalf("accepted=%t err=%v", err == nil, err)
			}
		})
	}
}

func TestCanonical_PythonEncoding(t *testing.T) {
	cases := []struct{ input, want string }{
		{`{"x":1e0}`, `{"x":1.0}`},
		{`{"x":1e-4}`, `{"x":0.0001}`},
		{`{"x":1e-5}`, `{"x":1e-05}`},
		{`{"x":1e15}`, `{"x":1000000000000000.0}`},
		{`{"x":1e16}`, `{"x":1e+16}`},
		{`{"x":-0}`, `{"x":0}`},
		{`{"x":-0.0}`, `{"x":-0.0}`},
		{"{\"x\":\"\\u2028\"}", "{\"x\":\"\u2028\"}"},
		{`{"x":[]}`, `{"x":[]}`},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			d := json.NewDecoder(bytes.NewBufferString(tc.input))
			d.UseNumber()
			v, err := readValue(d)
			if err != nil {
				t.Fatal(err)
			}
			got, err := canonical(v)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
