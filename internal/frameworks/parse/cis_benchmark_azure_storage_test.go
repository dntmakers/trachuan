package parse

import (
	"strings"
	"testing"
)

func TestCISBenchmark_AzureStorageBinding(t *testing.T) {
	const name = "cisbenchazurestorage-v2-0-1-pdf"
	table := Default()
	entry, ok := table.Requirements(name)
	if !ok || !table.NeedsPDF(name) || entry.EditionCode != "cisbenchazurestorage" || entry.EditionVersion != "v2.0.1" || entry.SourceSHA != cisAzureStorage201SHA || entry.Revision != "1" || entry.Role != "text" || entry.Format != "pdf" || !entry.Layout || !entry.BBox || entry.OCRPages || entry.Replacement != 0 || entry.CitationScheme != "cis-benchmark" {
		t.Fatal("missing or incorrect Storage binding")
	}
	in, other := cisFixtureDocument()
	in.Layout[0] = "PrivateSample"
	for _, e := range []struct{ code, version, revision string }{{"other", "v2.0.1", "1"}, {"cisbenchazurestorage", "v2.0.2", "1"}, {"cisbenchazurestorage", "v2.0.1", "2"}} {
		binding := cisBenchmarkPDF(e.code, e.version, e.revision, cisAzureStorage201SHA, cisAzureStorage201())
		if got, err := binding.cisBinding.parse(in, cisAzureStorage201SHA, new(1)); err == nil || got != nil || err.Error() != "source fingerprint mismatch" {
			t.Errorf("accepted mismatched edition %v", e)
		}
	}
	if got, err := cisBenchmarkPages(in, strings.Repeat("e", 64), cisAzureStorage201()); err == nil || got != nil || err.Error() != "source fingerprint mismatch" {
		t.Fatal("accepted another fingerprint for Storage")
	}
	for _, sha := range []string{strings.Repeat("e", 64), cisAzureStorage201SHA} {
		got, err := table.ParsePDF(name, in, sha, new(1))
		if got != nil || err == nil || strings.Contains(err.Error(), in.Layout[0]) || (sha != cisAzureStorage201SHA) != (err.Error() == "source fingerprint mismatch") {
			t.Fatal("wrong fingerprint gate or exposed content")
		}
	}
	if got, err := cisBenchmarkPages(in, cisAzureStorage201SHA, other); err == nil || got != nil || err.Error() != "source fingerprint mismatch" {
		t.Fatal("accepted Storage input under another profile")
	}
}

func TestCISBenchmark_AzureStorageTitles(t *testing.T) {
	for _, tc := range []struct {
		title string
		ok    bool
	}{
		{"Amber-   Rain", true}, {"Amber-\nRain", true}, {"Amber-Rain", false}, {"Amber- rain", false}, {"Rain Amber-", false}, {"Amber- Rain!", false},
	} {
		r := cisChecklistRow{ID: "1", Page: 290, Title: tc.title}
		h := cisBodyHeading{ID: "1", Page: 17, Title: "Amber- Rain"}
		nodes, err := cisBenchmarkInventory([]cisChecklistRow{r}, []cisBodyHeading{h}, cisAzureStorage201SHA, cisExceptions{}, true)
		if (err == nil) != tc.ok || err == nil && (len(nodes) != 1 || nodes[0].PublisherTitle != h.Title) {
			t.Errorf("title %q: %v", tc.title, err)
		}
	}
}
