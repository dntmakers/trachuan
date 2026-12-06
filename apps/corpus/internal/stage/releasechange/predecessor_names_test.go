package releasechange

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestValidateCurrentOptInRelease_Matrix(t *testing.T) {
	nines44 := "20990101_" + strings.Repeat("9", 44)
	nines45 := "20990101_" + strings.Repeat("9", 45)
	cases := []struct {
		name    string
		country string
		rel     string
		current bool
		hist    bool
	}{
		{"bare date", "vn", "20990101", false, true},
		{"leading zero suffix", "vn", "20990101_01", false, false},
		{"zero suffix", "vn", "20990101_0", false, false},
		{"three digit suffix", "vn", "20990101_100", true, true},
		{"invalid leap day", "vn", "20990229_1", false, false},
		{"valid leap day", "vn", "20000229_1", true, true},
		{"year zero", "vn", "00000101_1", false, false},
		{"exact 63 byte db name", "vn", nines44, true, true},
		{"overflow 64 byte db name", "vn", nines45, false, true},
		{"beyond int64 within 63 bytes", "vn", "20990101_9223372036854775808", true, true},
		{"bad country", "VN", "20990101_1", false, true},
		{"none", "vn", "none", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidateCurrentOptInRelease(tc.country, tc.rel) == nil; got != tc.current {
				t.Fatalf("ValidateCurrentOptInRelease(%q,%q) = %v, want %v", tc.country, tc.rel, got, tc.current)
			}
			if got := ValidateHistoricalRelease(tc.rel) == nil; got != tc.hist {
				t.Fatalf("ValidateHistoricalRelease(%q) = %v, want %v", tc.rel, got, tc.hist)
			}
		})
	}
}

func TestCompareVerifiedReleases_SharedVectorsAndLargeSuffix(t *testing.T) {
	data, err := os.ReadFile("../../../../../deploy/github/testdata/gap-policy/predecessor-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors struct {
		Releases [][]any `json:"releases"`
		Order    [][]any `json:"order"`
	}
	if err = json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, row := range vectors.Releases {
		value, ok := row[0].(string)
		if !ok {
			continue
		}
		want := row[1].(bool)
		if got := ValidateHistoricalRelease(value) == nil; got != want {
			t.Fatalf("ValidateHistoricalRelease(%q) = %v, want %v", value, got, want)
		}
	}
	for _, row := range vectors.Order {
		left, right := row[0].(string), row[1].(string)
		want := int(row[2].(float64))
		got, cmpErr := CompareVerifiedReleases(left, right)
		if cmpErr != nil || got != want {
			t.Fatalf("CompareVerifiedReleases(%q,%q) = (%d,%v), want %d", left, right, got, cmpErr, want)
		}
	}
	bigLeft := "20990101_" + strings.Repeat("9", 5000)
	bigRight := "20990101_1" + strings.Repeat("0", 5000)
	got, err := CompareVerifiedReleases(bigLeft, bigRight)
	if err != nil || got != -1 {
		t.Fatalf("5000 vs 5001 digit suffix = (%d,%v), want -1", got, err)
	}
}

func TestValidateIdentityStream_GoldenAndMutations(t *testing.T) {
	goldenBytes, err := os.ReadFile("testdata/identity.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	validated, err := ValidateIdentityStream(bytes.NewReader(goldenBytes))
	if err != nil {
		t.Fatalf("golden identity.jsonl rejected: %v", err)
	}
	header := validated.Header()
	if !validated.Validated() || validated.SHA256() != sha256BytesHex(goldenBytes) || validated.Bytes() != int64(len(goldenBytes)) || header.Schema != 1 || header.Bindings.Rel != "20990102_1" {
		t.Fatalf("validated = %+v, header = %+v", validated, header)
	}
	lines := strings.Split(strings.TrimSuffix(string(goldenBytes), "\n"), "\n")
	headerLine := lines[0] + "\n"
	cases := map[string]string{
		"empty":                 "",
		"wrong schema":          strings.Replace(headerLine, `"schema":1`, `"schema":2`, 1),
		"duplicate header key":  strings.Replace(headerLine, `"schema":1`, `"schema":1,"schema":1`, 1),
		"unknown header field":  strings.Replace(headerLine, `"schema":1`, `"schema":1,"extra":1`, 1),
		"blank line":            headerLine + "\n",
		"document out of order": headerLine + lines[2] + "\n" + lines[1] + "\n",
		"duplicate document":    headerLine + lines[1] + "\n" + lines[1] + "\n",
		"provision before doc":  headerLine + lines[7] + "\n" + lines[1] + "\n",
		"orphan provision":      headerLine + lines[7] + "\n",
		"provision out of ord":  headerLine + lines[1] + "\n" + lines[8] + "\n" + lines[7] + "\n",
		"duplicate provision":   headerLine + lines[1] + "\n" + lines[7] + "\n" + lines[7] + "\n",
		"unsorted nodes":        headerLine + lines[1] + "\n" + strings.Replace(lines[7], `["1.1.a"]`, `["1.1.b","1.1.a"]`, 1) + "\n",
		"relation out of order": headerLine + lines[15] + "\n" + lines[14] + "\n",
		"duplicate relation":    headerLine + lines[14] + "\n" + lines[14] + "\n",
		"zero relation count":   headerLine + strings.Replace(lines[14], `"count":1`, `"count":0`, 1) + "\n",
		"overlong line":         headerLine + `{"type":"document","key":"` + strings.Repeat("a", lineLimit+1) + `","absent":true}` + "\n",
		"trailing json on line": headerLine + lines[1] + `{}` + "\n",
		"invalid utf8":          headerLine + string([]byte{0xff, '\n'}),
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if _, streamErr := ValidateIdentityStream(strings.NewReader(content)); streamErr == nil {
				t.Fatalf("accepted invalid identity stream %q", name)
			}
		})
	}
}
