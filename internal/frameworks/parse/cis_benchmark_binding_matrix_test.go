package parse

import "testing"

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
