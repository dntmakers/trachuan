package parse

import "testing"

func TestCISBenchmark_TitleTokens(t *testing.T) {
	for _, tc := range []struct {
		title      string
		same, kept bool
	}{
		{"Paper- Clock", true, true}, {"Paper-   Clock", true, true}, {"Paper-\nClock", true, true},
		{"Paper-Clock", false, true}, {"Paper- clock", false, true}, {"Clock Paper-", false, true}, {"Paper- Clock dial", false, true}, {"Paper Clock", false, true},
	} {
		for _, on := range []bool{false, true} {
			rows := []cisChecklistRow{{ID: "1", Page: 9, Title: tc.title}}
			heads := []cisBodyHeading{{ID: "1", Page: 3, Title: "Paper- Clock"}}
			nodes, err := cisBenchmarkInventory(rows, heads, cisFixtureDigest, cisExceptions{}, on)
			want := tc.kept
			if on {
				want = tc.same
			}
			if (err == nil) != want || (nodes == nil) == want {
				t.Errorf("setting %t, title %q: %v", on, tc.title, err)
			}
			if err != nil && err.Error() != "benchmark title mismatch" {
				t.Errorf("wrong title error: %v", err)
			}
		}
	}
}

func TestCISBenchmark_TitleTokensSetting(t *testing.T) {
	off := map[string]bool{
		"cisbenchgcpfoundation-v5-0-1-pdf":    true,
		"cisbenchawsfoundations-v7-1-0-pdf":   true,
		"cisbenchocifoundations-v3-1-2-pdf":   true,
		"cisbenchazurefoundations-v7-0-0-pdf": true,
		"cisbenchazureaiml-v1-0-0-pdf":        true,
	}
	for _, spec := range cisKnownBenchmarks() {
		if spec.profile().titleTokens == off[spec.id] {
			t.Errorf("wrong title-token setting for %s", spec.id)
		}
	}
	in, p := cisFixtureDocument()
	if _, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err != nil {
		t.Fatal(err)
	}
	p.titleTokens = true
	if nodes, err := cisBenchmarkPagesResolved(in, cisFixtureDigest, p); err == nil || nodes != nil || err.Error() != "benchmark title mismatch" {
		t.Errorf("profile setting was not applied: %v", err)
	}
}
