package parse

import (
	"strings"
	"testing"
)

func TestCISBenchmark_AIMLBindingIdentity(t *testing.T) {
	cisCheckBindingIdentity(t, "cisbenchazureaiml-v1-0-0-pdf", "cisbenchazureaiml", "v1.0.0", cisAzureAIML100SHA, cisAzureAIML100())
}

func TestCISBenchmark_ComputeBindingIdentity(t *testing.T) {
	cisCheckBindingIdentity(t, "cisbenchazurecompute-v2-0-1-pdf", "cisbenchazurecompute", "v2.0.1", cisAzureCompute201SHA, cisAzureCompute201())
}

func TestCISBenchmark_DatabaseBindingIdentity(t *testing.T) {
	cisCheckBindingIdentity(t, "cisbenchazuredatabase-v2-0-1-pdf", "cisbenchazuredatabase", "v2.0.1", cisAzureDatabase201SHA, cisAzureDatabase201())
}

func TestCISBenchmark_StorageBindingIdentity(t *testing.T) {
	cisCheckBindingIdentity(t, "cisbenchazurestorage-v2-0-1-pdf", "cisbenchazurestorage", "v2.0.1", cisAzureStorage201SHA, cisAzureStorage201())
}

func TestCISBenchmark_ComputeEditionFlags(t *testing.T) {
	cisCheckEditionFlags(t, "cisbenchazurecompute", func(p *cisProfile, summary bool) { p.text.compute, p.summary.compute = true, summary })
}

func TestCISBenchmark_DatabaseEditionFlags(t *testing.T) {
	cisCheckEditionFlags(t, "cisbenchazuredatabase", func(p *cisProfile, summary bool) { p.text.database, p.summary.database = true, summary })
}

func TestCISBenchmark_StorageEditionFlags(t *testing.T) {
	cisCheckEditionFlags(t, "cisbenchazurestorage", func(p *cisProfile, summary bool) { p.text.storage, p.summary.storage = true, summary })
}

func cisCheckEditionFlags(t *testing.T, code string, set func(*cisProfile, bool)) {
	t.Helper()
	for _, spec := range cisKnownBenchmarks() {
		t.Run(spec.code, func(t *testing.T) {
			p := spec.profile()
			set(&p, spec.code != code)
			if p.geometry.validate(&p.main, &p.text, &p.summary, &p.regions) == nil {
				t.Error("accepted inconsistent or overlapping edition flags")
			}
		})
	}
}

func cisCheckBindingIdentity(t *testing.T, id, code, version, sha string, profile cisProfile) {
	t.Helper()
	t.Run("registered", func(t *testing.T) {
		entry, ok := Default().Requirements(id)
		if !ok || entry.Revision != "1" || entry.SourceSHA != sha || entry.EditionCode != code || entry.EditionVersion != version {
			t.Fatal("missing binding")
		}
	})
	t.Run("fake profile", func(t *testing.T) {
		entry := cisBenchmarkPDF("invented", "v1", "1", cisFixtureDigest, profile)
		if _, ok := (Table{"invented": entry}).Requirements("invented"); ok {
			t.Fatal("accepted profile with fake identity")
		}
	})
	t.Run("unknown source", func(t *testing.T) {
		altered := profile
		altered.geometry.width++
		if cisBenchmarkProfileMatches(cisFixtureDigest, altered) {
			t.Fatal("accepted flag with unknown source")
		}
	})
}

func TestCISBenchmark_CurrentBindingOnly(t *testing.T) {
	for _, spec := range cisKnownBenchmarks() {
		t.Run(spec.id, func(t *testing.T) {
			stale := "1"
			if spec.revision == "1" {
				stale = "99"
			}
			if spec.revision == "4" {
				stale = "3"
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

func TestCISBenchmark_EveryBinding(t *testing.T) {
	specs := cisKnownBenchmarks()
	if len(specs) < 8 {
		t.Fatalf("known bindings: %d", len(specs))
	}
	for i, spec := range specs {
		other := specs[(i+1)%len(specs)]
		t.Run(spec.id, func(t *testing.T) {
			matches := 0
			for _, candidate := range specs {
				if candidate.id == spec.id || candidate.sha == spec.sha || candidate.code == spec.code && candidate.version == spec.version {
					matches++
				}
			}
			id, _, known, err := Default().CISBenchmarkEdition(spec.code, spec.version)
			if matches != 1 || err != nil || !known || id != spec.id {
				t.Fatalf("identity resolves to %d bindings: %v", matches, err)
			}
			for name, mutate := range map[string]func(*PDFParser){
				"valid":            func(*PDFParser) {},
				"swapped edition":  func(p *PDFParser) { p.EditionCode, p.EditionVersion = other.code, other.version },
				"swapped digest":   func(p *PDFParser) { p.SourceSHA = other.sha },
				"swapped binding":  func(p *PDFParser) { p.cisBinding = Default()[other.id].cisBinding },
				"swapped role":     func(p *PDFParser) { p.Role = "catalog" },
				"unknown revision": func(p *PDFParser) { p.Revision = "99" },
			} {
				entry := Default()[spec.id]
				mutate(&entry)
				table := Table{spec.id: entry}
				_, ok := table.Requirements(spec.id)
				if valid := name == "valid"; ok != valid || table.NeedsPDF(spec.id) != valid || (table.Validate() == nil) != valid {
					t.Errorf("unexpected result for %s", name)
				}
			}
		})
	}
}
