package parse

import (
	"strings"
	"testing"
)

func TestCISBenchmark_CurrentBindingOnly(t *testing.T) {
	for _, spec := range cisKnownBenchmarks() {
		t.Run(spec.id, func(t *testing.T) {
			stale := "1"
			if spec.revision == "3" {
				stale = "2"
			}
			for name, mutate := range map[string]func(*PDFParser){
				"revision":         func(p *PDFParser) { p.Revision = stale },
				"binding revision": func(p *PDFParser) { p.cisBinding.revision = stale },
				"sha":              func(p *PDFParser) { p.SourceSHA = strings.Repeat("a", 64) },
				"code":             func(p *PDFParser) { p.EditionCode = "invented" },
				"version":          func(p *PDFParser) { p.EditionVersion = "invented" },
				"profile":          func(p *PDFParser) { p.cisBinding.profile.geometry.width++ },
				"layout":           func(p *PDFParser) { p.Layout = false },
				"bbox":             func(p *PDFParser) { p.BBox = false },
			} {
				t.Run(name, func(t *testing.T) {
					entry := Default()[spec.id]
					mutate(&entry)
					table := Table{spec.id: entry}
					if _, ok := table.Requirements(spec.id); ok || table.NeedsPDF(spec.id) || table.Validate() == nil {
						t.Fatal("accepted mutated binding")
					}
				})
			}
		})
	}
}

func TestCISBenchmark_ForeignProfileRejectedAtLookup(t *testing.T) {
	for _, spec := range cisKnownBenchmarks() {
		t.Run(spec.id, func(t *testing.T) {
			entry := cisBenchmarkPDF("invented", "v1", "1", cisFixtureDigest, spec.profile())
			table := Table{"invented": entry}
			if _, ok := table.Requirements("invented"); ok || table.NeedsPDF("invented") || table.Validate() == nil {
				t.Fatal("accepted foreign profile")
			}
		})
	}
}

func TestCISBenchmark_ProfileIdentityMatrix(t *testing.T) {
	for _, source := range cisKnownBenchmarks() {
		for _, candidate := range cisKnownBenchmarks() {
			t.Run(source.id+"/"+candidate.id, func(t *testing.T) {
				if got := cisBenchmarkProfileMatches(source.sha, candidate.profile()); got != (source.id == candidate.id) {
					t.Fatal("profile matched the wrong source")
				}
				entry := cisBenchmarkPDF(source.code, source.version, source.revision, source.sha, candidate.profile())
				if got := entry.Validate() == nil; got != (source.id == candidate.id) {
					t.Fatal("binding accepted the wrong profile")
				}
			})
		}
	}
	if cisBenchmarkProfileMatches(cisFixtureDigest, cisAzureFoundations700()) {
		t.Fatal("unknown source accepted Azure profile")
	}
}
