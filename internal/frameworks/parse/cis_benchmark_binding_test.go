package parse

import (
	"strings"
	"testing"
)

func TestCISBenchmark_Binding(t *testing.T) {
	const name = "cisbenchgcpfoundation-v5-0-1-pdf"
	const sha = "d0a0c2fba2b650f1dd291499ec3f0fa349447986de4585a551be6c5a9931d969"
	const sentinel = "InventedPrivateSentinel"
	t.Run("invented edition", func(t *testing.T) {
		in, profile := cisFixtureDocument()
		table := Table{"invented": cisBenchmarkPDF("invented", "v1", "1", cisFixtureDigest, profile)}
		count := 1
		got, err := table.ParsePDF("invented", in, cisFixtureDigest, &count)
		if err != nil || got == nil || len(got.Nodes) != 1 || got.Nodes[0].Body != cisFixtureBodyText {
			t.Fatalf("valid invented edition failed: %v", err)
		}
		for _, wrong := range []*int{nil, new(-1), new(0), new(2)} {
			if result, err := table.ParsePDF("invented", in, cisFixtureDigest, wrong); err == nil || result != nil {
				t.Error("wrong count returned a successful or partial result")
			}
		}
		in.Layout[0] = sentinel
		if result, err := table.ParsePDF("invented", in, cisFixtureDigest, &count); err == nil || result != nil || strings.Contains(err.Error(), sentinel) {
			t.Fatal("invalid input disclosed private text or returned a partial result")
		}
	})
	table := Default()
	entry, ok := table.Requirements(name)
	if !ok || entry.Revision != "2" || entry.EditionCode != "cisbenchgcpfoundation" || entry.EditionVersion != "v5.0.1" || entry.SourceSHA != sha || entry.Role != "text" || entry.Format != "pdf" || !entry.Layout || !entry.BBox || entry.OCRPages || entry.Replacement != 0 || !table.NeedsPDF(name) {
		t.Fatal("missing or invalid GCP benchmark binding")
	}
	in, _ := cisFixtureDocument()
	count := 1
	if result, err := table.ParsePDF(name, in, cisFixtureDigest, &count); err == nil || err.Error() != "source fingerprint mismatch" || result != nil {
		t.Fatal("accepted wrong source or inspected input before fingerprint")
	}
	in.Layout[0] = sentinel
	if result, err := table.ParsePDF(name, in, sha, &count); err == nil || result != nil || strings.Contains(err.Error(), sentinel) {
		t.Fatal("accepted unverified input or disclosed private content")
	}
}
