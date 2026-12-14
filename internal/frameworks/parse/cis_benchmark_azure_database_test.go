package parse

import (
	"strings"
	"testing"
)

const cisDatabaseTestSHA = "0129a2f2141ac0fb741b10a553699c73c8ba1805e83bd15d0e8c3e5703f05353"

func TestCISBenchmark_AzureDatabaseBinding(t *testing.T) {
	const name = "cisbenchazuredatabase-v2-0-1-pdf"
	table := Default()
	entry, ok := table.Requirements(name)
	if !ok || !table.NeedsPDF(name) || entry.EditionCode != "cisbenchazuredatabase" || entry.EditionVersion != "v2.0.1" || entry.SourceSHA != cisDatabaseTestSHA || entry.Revision != "1" || entry.Role != "text" || entry.Format != "pdf" || !entry.Layout || !entry.BBox || entry.OCRPages || entry.Replacement != 0 || entry.CitationScheme != "cis-benchmark" {
		t.Fatal("missing or incorrect Database binding")
	}
	in, other := cisFixtureDocument()
	in.Layout[0] = "PrivateSample"
	for _, sha := range []string{cisAzureFoundations700SHA, cisAzureAIML100SHA, cisAzureCompute201SHA, cisDatabaseTestSHA} {
		got, err := table.ParsePDF(name, in, sha, new(1))
		if got != nil || err == nil || strings.Contains(err.Error(), in.Layout[0]) || (sha != cisDatabaseTestSHA) != (err.Error() == "source fingerprint mismatch") {
			t.Fatal("wrong fingerprint gate or exposed content")
		}
	}
	for _, e := range []struct{ code, version, revision string }{
		{"other", "v2.0.1", "1"}, {"cisbenchazuredatabase", "v2.0.2", "1"}, {"cisbenchazuredatabase", "v2.0.1", "2"},
	} {
		binding := cisBenchmarkPDF(e.code, e.version, e.revision, cisDatabaseTestSHA, cisAzureDatabase201())
		if got, err := binding.cisBinding.parse(in, cisDatabaseTestSHA, new(1)); err == nil || got != nil || err.Error() != "source fingerprint mismatch" {
			t.Errorf("accepted mismatched edition %v", e)
		}
	}
	if got, err := cisBenchmarkPages(in, cisDatabaseTestSHA, other); err == nil || got != nil || err.Error() != "source fingerprint mismatch" {
		t.Fatal("accepted Database input under another profile")
	}
}
