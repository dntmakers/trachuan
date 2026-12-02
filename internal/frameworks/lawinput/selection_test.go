package lawinput

import "testing"

func TestParseSelection_Valid(t *testing.T) {
	cases := []struct {
		raw  string
		want Selection
	}{
		{"vn/20990101=/tmp/law-rel", Selection{Country: "vn", Rel: "20990101", Dir: "/tmp/law-rel"}},
		{"vn/20990102_1=/private/var/releases/vn", Selection{Country: "vn", Rel: "20990102_1", Dir: "/private/var/releases/vn"}},
		{"vn/20261127_12=/tmp/a=b/dir", Selection{Country: "vn", Rel: "20261127_12", Dir: "/tmp/a=b/dir"}},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := ParseSelection(tc.raw)
			if err != nil {
				t.Fatalf("ParseSelection(%q): %v", tc.raw, err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseSelection_RefusesInvalid(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"no-equals", "vn/20990101"},
		{"no-slash", "vn20990101=/tmp/dir"},
		{"extra-slash", "vn/20990101/extra=/tmp/dir"},
		{"unsupported-country", "us/20990101=/tmp/dir"},
		{"uppercase-country", "VN/20990101=/tmp/dir"},
		{"empty-country", "/20990101=/tmp/dir"},
		{"empty-rel", "vn/=/tmp/dir"},
		{"year-zero", "vn/00000101=/tmp/dir"},
		{"impossible-date", "vn/20990230=/tmp/dir"},
		{"zero-suffix", "vn/20990101_0=/tmp/dir"},
		{"leading-zero-suffix", "vn/20990101_01=/tmp/dir"},
		{"bad-rel-chars", "vn/20990101-1=/tmp/dir"},
		{"empty-dir", "vn/20990101="},
		{"relative-dir", "vn/20990101=rel/dir"},
		{"dot-dir", "vn/20990101=."},
		{"unclean-dir", "vn/20990101=/tmp/../dir"},
		{"trailing-slash", "vn/20990101=/tmp/dir/"},
		{"root-dir", "vn/20990101=/"},
		{"nul-in-dir", "vn/20990101=/tmp/a\x00b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := ParseSelection(tc.raw); err == nil {
				t.Fatalf("ParseSelection(%q) = %+v, want error", tc.raw, got)
			}
		})
	}
}

func TestParseSelections_DuplicateAndEmpty(t *testing.T) {
	got, err := ParseSelections(nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("ParseSelections(nil) = %+v, %v", got, err)
	}
	got, err = ParseSelections([]string{"vn/20990101=/tmp/law"})
	if err != nil || len(got) != 1 || got[0].Country != "vn" {
		t.Fatalf("ParseSelections(single) = %+v, %v", got, err)
	}
	if _, err = ParseSelections([]string{"vn/20990101=/tmp/a", "vn/20990102=/tmp/b"}); err == nil {
		t.Fatal("accepted duplicate country")
	}
	if _, err = ParseSelections([]string{"vn/20990101=/tmp/a", "vn/20990101=/tmp/a"}); err == nil {
		t.Fatal("accepted identical duplicate country")
	}
}
