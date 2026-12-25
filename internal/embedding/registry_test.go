package embedding

import (
	"testing"
)

func TestEmbeddedRegistry_ListsBothPairsWithoutAdmission(t *testing.T) {
	registry, err := EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if registry.Revision() != 1 {
		t.Errorf("revision = %d, want 1", registry.Revision())
	}
	reference := PairHashes{
		Document: "13a832d5b076a4ecac77ea73c35c5fae8fe735c7aa2763c6b74dfef65d14d5ec",
		Query:    "63ac35af615196ceda67fda05fb5abdbfd30128ef7275899f4cf621fcaed333c",
	}
	candidate := PairHashes{
		Document: "9b33033e9ce96afe73fe0e709a4937e6734f4fe082fefd732ee0076323d19351",
		Query:    "7c6ed8c0bceeb7f0ef7e88d368bc7b354939f781bea119c1825dc1270dfda886",
	}
	for _, tc := range []struct {
		name                      string
		hashes                    PairHashes
		id                        string
		documentLang, queryLang   string
		compatibleWithServicePair bool
	}{
		{"reference", reference, "python-3-14-10_go-1-27-3", "python 3.14.10", "go 1.27.3", true},
		{"candidate", candidate, "python-3-14-11_go-1-27-5", "python 3.14.11", "go 1.27.5", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pair, ok := registry.Lookup(tc.hashes)
			if !ok || pair.ID != tc.id || pair.Hashes() != tc.hashes || pair.Document.Language != tc.documentLang || pair.Query.Language != tc.queryLang {
				t.Errorf("Lookup = %+v, %v", pair, ok)
			}
			if got := registry.Compatible(tc.hashes, registry.Service().Hashes()); got != tc.compatibleWithServicePair {
				t.Errorf("compatible with the service pair = %v, want %v", got, tc.compatibleWithServicePair)
			}
		})
	}
	for _, crossed := range []PairHashes{{reference.Document, candidate.Query}, {candidate.Document, reference.Query}} {
		if _, ok := registry.Lookup(crossed); ok || registry.Compatible(crossed, crossed) || registry.Compatible(crossed, reference) || registry.Compatible(candidate, crossed) {
			t.Errorf("crossed pair %+v was accepted", crossed)
		}
	}
}

func TestEmbeddedRegistry_SelectsThePinnedRecipes(t *testing.T) {
	registry, err := EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for name, pair := range map[string]Pair{"service": registry.Service(), "writer": registry.Writer()} {
		if pair.Document != DocumentRecipe1() || pair.Query != QueryRecipe1() {
			t.Errorf("%s pair = %+v, want the pinned recipes", name, pair)
		}
	}
}

func TestEmbeddedRegistry_LoadsOnce(t *testing.T) {
	first, err := EmbeddedRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if second, secondErr := EmbeddedRegistry(); secondErr != nil || first != second {
		t.Fatalf("second load = %p, %v, want %p", second, secondErr, first)
	}
}
