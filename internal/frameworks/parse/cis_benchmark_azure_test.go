package parse

import (
	"slices"
	"strings"
	"testing"
)

func TestCISBenchmark_Azure(t *testing.T) {
	const name = "cisbenchazurefoundations-v7-0-0-pdf"
	const code = "cisbenchazurefoundations"
	const version = "v7.0.0"
	const sha = "3d6cdb6cfa291d59bb7cd2bb73ef4cd04c9549811d1802a87b64d9081551b8c1"
	t.Run("invented omissions and wraps", func(t *testing.T) {
		in, p := cisFixtureDocument()
		want := cisFixtureBodyText
		for _, v := range []struct {
			page, block int
			value       string
		}{
			{8, 9, "Impact:\nNone."}, {9, 8, "Additional Information:\nRead twice."}, {9, 4, "Default Value:\nStill."},
		} {
			page := &in.BBox[v.page]
			page.Blocks = slices.Delete(page.Blocks, v.block, v.block+2)
			in.Layout[v.page] = strings.Replace(in.Layout[v.page], "  "+strings.ReplaceAll(v.value, "\n", "\n  ")+"\n", "", 1)
			want = strings.Replace(want, v.value+"\n\n", "", 1)
		}
		p.gridSHA = cisDocumentGrid(9, 15, 11)
		p.summary = cisLocalSummary()
		idx := p.regions.summary - 1
		in.BBox[idx].Blocks[6] = cisFixtureBlock(95, 94, 10, "Clock", "3.2 positions (Manual)")
		in.BBox[idx].Blocks[6].Lines[1] = cisFixtureBlock(95, 106, 10, "3.2 positions (Manual)").Lines[0]
		in.Layout[idx] = strings.Replace(in.Layout[idx], "1   Clock (Manual)  ☐  ☐", "Clock\n1   ☐  ☐\n3.2 positions (Manual)", 1)
		fixture := Table{"invented": cisBenchmarkPDF("invented", "v1", "1", cisFixtureDigest, p)}
		got, err := fixture.ParsePDF("invented", in, cisFixtureDigest, new(1))
		if err != nil || got == nil || len(got.Nodes) != 1 || got.Nodes[0].Body != want || got.Nodes[0].CitationNorm != "1" {
			t.Fatalf("lost optional field boundaries or numeric wrap: %v", err)
		}
		if bad, err := fixture.ParsePDF("invented", in, cisFixtureDigest, new(2)); err == nil || bad != nil {
			t.Fatal("accepted wrong total")
		}
	})
	t.Run("cross edition", func(t *testing.T) {
		in, p := cisFixtureDocument()
		if got, e := cisBenchmarkPages(in, sha, p); e == nil || got != nil || e.Error() != "source fingerprint mismatch" {
			t.Error("accepted Azure source under another profile")
		}
		for _, tc := range []struct{ code, version string }{{"other", version}, {code, "v7.0.1"}} {
			entry := cisBenchmarkPDF(tc.code, tc.version, "1", sha, p)
			if got, e := entry.cisBinding.parse(in, sha, new(1)); e == nil || got != nil {
				t.Error("accepted another Azure edition")
			}
		}
	})
	t.Run("source and edition", func(t *testing.T) {
		table := Default()
		entry, ok := table.Requirements(name)
		if !ok || entry.EditionCode != code || entry.EditionVersion != version || entry.Revision != "2" || entry.SourceSHA != sha || entry.Role != "text" || entry.Format != "pdf" || !entry.Layout || !entry.BBox || entry.OCRPages || entry.Replacement != 0 || !table.NeedsPDF(name) {
			t.Fatal("missing or invalid Azure benchmark binding")
		}
		in, _ := cisFixtureDocument()
		in.Layout[0] = "InventedAzureMarker"
		for _, digest := range []string{cisGCPFoundation501SHA, cisAWSFoundations710SHA, sha} {
			result, err := table.ParsePDF(name, in, digest, new(1))
			if err == nil || result != nil || strings.Contains(err.Error(), in.Layout[0]) || (digest != sha && err.Error() != "source fingerprint mismatch") {
				t.Fatal("accepted invalid input or exposed text")
			}
		}
	})
}
