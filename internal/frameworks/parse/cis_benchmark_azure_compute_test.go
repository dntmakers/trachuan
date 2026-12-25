package parse

import (
	"strings"
	"testing"
)

const cisComputeTestSHA = "5c74bc72b6e4be26b07507c2756006f8326ab31ca6cebbd68d116545b3e73fb3"

func TestCISBenchmark_AzureComputeBinding(t *testing.T) {
	const name = "cisbenchazurecompute-v2-0-1-pdf"
	table := Default()
	entry, ok := table.Requirements(name)
	if !ok || !table.NeedsPDF(name) || entry.EditionCode != "cisbenchazurecompute" || entry.EditionVersion != "v2.0.1" || entry.SourceSHA != cisComputeTestSHA || entry.Revision != "1" || entry.Role != "text" || entry.Format != "pdf" || !entry.Layout || !entry.BBox || entry.OCRPages || entry.Replacement != 0 || entry.CitationScheme != "cis-benchmark" {
		t.Fatal("missing or incorrect Compute binding")
	}
	in, other := cisFixtureDocument()
	in.Layout[0] = "PrivateSample"
	for _, sha := range []string{cisAzureFoundations700SHA, cisGCPFoundation501SHA, cisComputeTestSHA} {
		got, err := table.ParsePDF(name, in, sha, new(1))
		if got != nil || err == nil || strings.Contains(err.Error(), in.Layout[0]) || (sha != cisComputeTestSHA) != (err.Error() == "source fingerprint mismatch") {
			t.Fatal("wrong fingerprint gate or exposed content")
		}
	}
	for _, e := range []struct{ code, version, revision string }{
		{"other", "v2.0.1", "1"}, {"cisbenchazurecompute", "v2.0.2", "1"}, {"cisbenchazurecompute", "v2.0.1", "2"},
	} {
		binding := cisBenchmarkPDF(e.code, e.version, e.revision, cisComputeTestSHA, cisAzureCompute201())
		if got, err := binding.cisBinding.parse(in, cisComputeTestSHA, new(1)); err == nil || got != nil || err.Error() != "source fingerprint mismatch" {
			t.Errorf("accepted mismatched edition %v", e)
		}
	}
	if got, err := cisBenchmarkPages(in, cisComputeTestSHA, other); err == nil || got != nil || err.Error() != "source fingerprint mismatch" {
		t.Fatal("accepted Compute input under another profile")
	}
}

func TestCISBenchmark_AzureComputeTitleTokens(t *testing.T) {
	for _, tc := range []struct {
		title string
		ok    bool
	}{
		{"Rêve-   Blue!", true}, {"Rêve-\nBlue!", true}, {"Rêve-Blue!", false}, {"Rêve- Blue", false},
		{"Rêve- blue!", false}, {"Rêve- Blue!", false}, {"Rêve- Blue!", false}, {"Blue! Rêve-", false},
	} {
		for _, status := range []cisAssessment{"", "Manual"} {
			r := cisChecklistRow{ID: "1", Title: tc.title, Page: 420, Assessment: status}
			h := cisBodyHeading{ID: "1", Title: "Rêve- Blue!", Page: 17, Assessment: status, Profile: status != ""}
			for _, sha := range []string{cisComputeTestSHA, cisDatabaseTestSHA, cisAzureFoundations700SHA} {
				nodes, err := cisBenchmarkInventory([]cisChecklistRow{r}, []cisBodyHeading{h}, sha, cisExceptions{}, sha != cisAzureFoundations700SHA)
				if (err == nil) != (tc.ok || sha == cisAzureFoundations700SHA) || err == nil && (len(nodes) != 1 || nodes[0].PublisherTitle != h.Title) {
					t.Errorf("title %q, assessment %q: %v", tc.title, status, err)
				}
			}
		}
	}
}
