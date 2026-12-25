package parse

import (
	"strings"
	"testing"
)

func TestCISBenchmark_FirstEditionCannotBeChanged(t *testing.T) {
	for _, spec := range cisKnownBenchmarks() {
		entry := Default()[spec.id]
		entry.FirstEdition = false
		if _, ok := (Table{spec.id: entry}).Requirements(spec.id); ok {
			t.Errorf("accepted mutated first-edition metadata for %s", spec.id)
		}
	}
}

func TestCISBenchmark_DefaultMatchesSpecifications(t *testing.T) {
	table := Default()
	for _, spec := range cisKnownBenchmarks() {
		entry, ok := table.Requirements(spec.id)
		if !ok || entry.Revision != spec.revision || entry.SourceSHA != spec.sha || entry.EditionCode != spec.code || entry.EditionVersion != spec.version {
			t.Fatalf("default table does not expose binding %q", spec.id)
		}
	}
}

func TestCISBenchmark_CustomCatalogCannotClaimEdition(t *testing.T) {
	for _, tc := range []struct{ code, version string }{
		{"cisbenchgcpfoundation", "v5.0.1"},
		{"cisbenchawsfoundations", "v7.1.0"},
		{"cisbenchocifoundations", "v3.1.2"},
		{"cisbenchazurefoundations", "v7.0.0"},
		{"cisbenchazureaiml", "v1.0.0"},
		{"cisbenchazurecompute", "v2.0.1"},
		{"cisbenchazuredatabase", "v2.0.1"},
		{"cisbenchazurestorage", "v2.0.1"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			called := false
			entry := PDFParser{Revision: "1", Legacy: true, Role: "catalog", Catalog: func([]byte, string, string, *int) (*Result, error) { called = true; return &Result{}, nil }}
			table := Table{"invented": entry}
			result, err := table.ParseCatalog("invented", []byte("invented"), tc.code, tc.version, nil)
			if err == nil || result != nil || called {
				t.Error("catalog callback received a known benchmark edition")
			}
			result, err = table.ParseCatalog("invented", []byte("invented"), "invented", "v1", nil)
			if err != nil || result == nil || !called {
				t.Error("custom catalog callback was not retained")
			}
		})
	}
}

func TestCISBenchmark_CustomParserCannotReceiveKnownDigest(t *testing.T) {
	for _, sha := range []string{cisGCPFoundation501SHA, cisAWSFoundations710SHA, cisOCIFoundations312SHA, cisAzureFoundations700SHA, cisAzureAIML100SHA, cisAzureCompute201SHA, cisAzureDatabase201SHA, cisAzureStorage201SHA} {
		t.Run(sha[:8], func(t *testing.T) {
			called := false
			entry := PDFParser{Revision: "1", SourceSHA: strings.Repeat("a", 64), Role: "text", Format: "pdf", Layout: true, Parse: func(PDFInputs, string, *int) (*Result, error) { called = true; return &Result{}, nil }}
			result, err := (Table{"invented": entry}).ParsePDF("invented", PDFInputs{}, sha, nil)
			if err == nil || result != nil || called {
				t.Error("custom callback received a known benchmark digest")
			}
			result, err = (Table{"invented": entry}).ParsePDF("invented", PDFInputs{}, entry.SourceSHA, nil)
			if err != nil || result == nil || !called {
				t.Error("custom parser callback was not retained")
			}
		})
	}
}

func TestCISBenchmark_RequirementsCanonicalCallback(t *testing.T) {
	for _, id := range []string{"cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchawsfoundations-v7-1-0-pdf", "cisbenchocifoundations-v3-1-2-pdf", "cisbenchazurefoundations-v7-0-0-pdf", "cisbenchazureaiml-v1-0-0-pdf", "cisbenchazurecompute-v2-0-1-pdf", "cisbenchazuredatabase-v2-0-1-pdf", "cisbenchazurestorage-v2-0-1-pdf"} {
		t.Run(id, func(t *testing.T) {
			entry := Default()[id]
			resolved, ok := (Table{id: entry}).Requirements(id)
			if !ok || resolved.Parse != nil || resolved.Catalog != nil {
				t.Fatal("known binding exposed a callback")
			}
			entry.Parse = func(PDFInputs, string, *int) (*Result, error) { return &Result{}, nil }
			if _, ok := (Table{id: entry}).Requirements(id); ok {
				t.Fatal("requirements accepted a replaced callback")
			}
		})
	}
}

func TestCISBenchmark_BidirectionalIdentity(t *testing.T) {
	for _, tc := range []struct{ id, code, version string }{
		{"cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchgcpfoundation", "v5.0.1"},
		{"cisbenchawsfoundations-v7-1-0-pdf", "cisbenchawsfoundations", "v7.1.0"},
		{"cisbenchocifoundations-v3-1-2-pdf", "cisbenchocifoundations", "v3.1.2"},
		{"cisbenchazurefoundations-v7-0-0-pdf", "cisbenchazurefoundations", "v7.0.0"},
		{"cisbenchazureaiml-v1-0-0-pdf", "cisbenchazureaiml", "v1.0.0"},
		{"cisbenchazurecompute-v2-0-1-pdf", "cisbenchazurecompute", "v2.0.1"},
		{"cisbenchazuredatabase-v2-0-1-pdf", "cisbenchazuredatabase", "v2.0.1"},
		{"cisbenchazurestorage-v2-0-1-pdf", "cisbenchazurestorage", "v2.0.1"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			_, synthetic := cisFixtureDocument()
			wrong := cisBenchmarkPDF(tc.code, tc.version, "1", cisFixtureDigest, synthetic)
			if err := wrong.Validate(); err == nil {
				t.Error("known edition accepted a synthetic fingerprint")
			}
			if _, ok := (Table{tc.id: wrong}).Requirements(tc.id); ok {
				t.Error("known edition accepted a synthetic binding")
			}
			spoof := Table{tc.id: cisBenchmarkPDF("invented", "v1", "1", cisFixtureDigest, synthetic)}
			if _, ok := spoof.Requirements(tc.id); ok {
				t.Error("known parser ID accepted an invented edition")
			}
			if err := spoof.Validate(); err == nil {
				t.Error("table accepted an invented known parser ID")
			}
			entry, ok := Default().Requirements(tc.id)
			if !ok {
				t.Fatal("missing known edition")
			}
			if _, ok := (Table{"invented": entry}).Requirements("invented"); ok {
				t.Error("known edition accepted an invented parser ID")
			}
		})
	}
}

func TestCISBenchmark_BoundCallbackDispatch(t *testing.T) {
	for _, id := range []string{"cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchawsfoundations-v7-1-0-pdf", "cisbenchocifoundations-v3-1-2-pdf", "cisbenchazurefoundations-v7-0-0-pdf", "cisbenchazureaiml-v1-0-0-pdf", "cisbenchazurecompute-v2-0-1-pdf", "cisbenchazuredatabase-v2-0-1-pdf", "cisbenchazurestorage-v2-0-1-pdf"} {
		t.Run(id, func(t *testing.T) {
			entry, ok := Default().Requirements(id)
			if !ok {
				t.Fatal("missing known edition")
			}
			table := Table{id: entry}
			if result, err := table.ParsePDF(id, PDFInputs{}, cisFixtureDigest, nil); err == nil || err.Error() != "source fingerprint mismatch" || result != nil {
				t.Error("bound parser bypassed fingerprint")
			}
			if id == "cisbenchocifoundations-v3-1-2-pdf" {
				count := 7
				result, err := table.ParsePDF(id, cisOCIFixture(), entry.SourceSHA, &count)
				if err == nil || result != nil {
					t.Fatal("bound parser accepted an invented literal inventory")
				}
			}
			called := false
			entry.Parse = func(PDFInputs, string, *int) (*Result, error) {
				called = true
				return &Result{}, nil
			}
			table[id] = entry
			if _, ok := table.Requirements(id); ok {
				t.Error("replaced callback was accepted")
			}
			if result, err := table.ParsePDF(id, PDFInputs{}, entry.SourceSHA, nil); err == nil || result != nil || called {
				t.Error("replaced callback ran")
			}
		})
	}
}

func TestCISBenchmark_KnownDigestRequiresBinding(t *testing.T) {
	for _, tc := range []struct{ code, version, sha string }{
		{"cisbenchgcpfoundation", "v5.0.1", cisGCPFoundation501SHA},
		{"cisbenchawsfoundations", "v7.1.0", cisAWSFoundations710SHA},
		{"cisbenchocifoundations", "v3.1.2", cisOCIFoundations312SHA},
		{"cisbenchazurefoundations", "v7.0.0", cisAzureFoundations700SHA},
		{"cisbenchazureaiml", "v1.0.0", cisAzureAIML100SHA},
		{"cisbenchazurecompute", "v2.0.1", cisAzureCompute201SHA},
		{"cisbenchazuredatabase", "v2.0.1", cisAzureDatabase201SHA},
		{"cisbenchazurestorage", "v2.0.1", cisAzureStorage201SHA},
	} {
		t.Run(tc.code, func(t *testing.T) {
			entry := PDFParser{Revision: "1", SourceSHA: tc.sha, EditionCode: tc.code, EditionVersion: tc.version, Role: "text", Format: "pdf", Layout: true, Parse: func(PDFInputs, string, *int) (*Result, error) { return nil, nil }}
			table := Table{"invented": entry}
			if _, ok := table.Requirements("invented"); ok {
				t.Error("known digest accepted without bound profile")
			}
			if result, err := table.ParsePDF("invented", PDFInputs{}, tc.sha, nil); err == nil || err.Error() != "unknown parser" || result != nil {
				t.Error("unbound digest reached parsing")
			}
		})
	}
}

func TestCISBenchmark_MutatedBindingMetadata(t *testing.T) {
	for _, tc := range []struct {
		name, id, code, version, sha, otherSHA string
		profile                                func() cisProfile
	}{
		{"gcp", "cisbenchgcpfoundation-v5-0-1-pdf", "cisbenchgcpfoundation", "v5.0.1", cisGCPFoundation501SHA, cisAWSFoundations710SHA, cisGCPFoundation501},
		{"aws", "cisbenchawsfoundations-v7-1-0-pdf", "cisbenchawsfoundations", "v7.1.0", cisAWSFoundations710SHA, cisOCIFoundations312SHA, cisAWSFoundations710},
		{"oci", "cisbenchocifoundations-v3-1-2-pdf", "cisbenchocifoundations", "v3.1.2", cisOCIFoundations312SHA, cisGCPFoundation501SHA, cisOCIFoundations312},
		{"azure", "cisbenchazurefoundations-v7-0-0-pdf", "cisbenchazurefoundations", "v7.0.0", cisAzureFoundations700SHA, cisGCPFoundation501SHA, cisAzureFoundations700},
		{"aiml", "cisbenchazureaiml-v1-0-0-pdf", "cisbenchazureaiml", "v1.0.0", cisAzureAIML100SHA, cisGCPFoundation501SHA, cisAzureAIML100},
		{"compute", "cisbenchazurecompute-v2-0-1-pdf", "cisbenchazurecompute", "v2.0.1", cisAzureCompute201SHA, cisGCPFoundation501SHA, cisAzureCompute201},
		{"database", "cisbenchazuredatabase-v2-0-1-pdf", "cisbenchazuredatabase", "v2.0.1", cisAzureDatabase201SHA, cisGCPFoundation501SHA, cisAzureDatabase201},
		{"storage", "cisbenchazurestorage-v2-0-1-pdf", "cisbenchazurestorage", "v2.0.1", cisAzureStorage201SHA, cisGCPFoundation501SHA, cisAzureStorage201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, change := range []string{"code", "version", "digest", "unknown digest", "scheme", "layout", "bbox", "amendment", "replacement"} {
				t.Run(change, func(t *testing.T) {
					entry := cisBenchmarkPDF(tc.code, tc.version, Default()[tc.id].Revision, tc.sha, tc.profile())
					switch change {
					case "code":
						entry.EditionCode = "invented"
					case "version":
						entry.EditionVersion = "v9.9.9"
					case "digest":
						entry.SourceSHA = tc.otherSHA
					case "unknown digest":
						entry.SourceSHA = strings.Repeat("a", 64)
					case "scheme":
						entry.CitationScheme = "other"
					case "layout":
						entry.Layout = false
					case "bbox":
						entry.BBox = false
					case "amendment":
						entry.AmendsCode, entry.AmendsVersion = tc.code, "v1"
					case "replacement":
						entry.Replacement, entry.ReplacementCount = '\a', 1
					}
					table := Table{tc.id: entry}
					if _, ok := table.Requirements(tc.id); ok {
						t.Error("mutated binding metadata accepted")
					}
					if result, err := table.ParsePDF(tc.id, PDFInputs{}, entry.SourceSHA, nil); err == nil || err.Error() != "unknown parser" || result != nil {
						t.Error("mutated binding reached parsing")
					}
				})
			}
		})
	}
}

func TestCISBenchmark_ExactEditionBinding(t *testing.T) {
	for _, tc := range []struct {
		name, code, version, revision, sha string
		profile                            func() cisProfile
	}{
		{"gcp", "cisbenchgcpfoundation", "v5.0.1", "4", cisGCPFoundation501SHA, cisGCPFoundation501},
		{"aws", "cisbenchawsfoundations", "v7.1.0", "2", cisAWSFoundations710SHA, cisAWSFoundations710},
		{"oci", "cisbenchocifoundations", "v3.1.2", "2", cisOCIFoundations312SHA, cisOCIFoundations312},
		{"azure", "cisbenchazurefoundations", "v7.0.0", "2", cisAzureFoundations700SHA, cisAzureFoundations700},
		{"aiml", "cisbenchazureaiml", "v1.0.0", "1", cisAzureAIML100SHA, cisAzureAIML100},
		{"compute", "cisbenchazurecompute", "v2.0.1", "1", cisAzureCompute201SHA, cisAzureCompute201},
		{"database", "cisbenchazuredatabase", "v2.0.1", "1", cisAzureDatabase201SHA, cisAzureDatabase201},
		{"storage", "cisbenchazurestorage", "v2.0.1", "1", cisAzureStorage201SHA, cisAzureStorage201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := cisBenchmarkPDF(tc.code, tc.version, tc.revision, tc.sha, tc.profile()).Validate(); err != nil {
				t.Fatalf("valid binding rejected: %v", err)
			}
			for _, change := range []string{"code", "version", "other profile", "altered profile"} {
				t.Run(change, func(t *testing.T) {
					code, version, profile := tc.code, tc.version, tc.profile()
					switch change {
					case "code":
						code = "invented"
					case "version":
						version = "v9.9.9"
					case "other profile":
						if tc.name == "gcp" {
							profile = cisAWSFoundations710()
						} else {
							profile = cisGCPFoundation501()
						}
					case "altered profile":
						profile.geometry.width++
					}
					entry := cisBenchmarkPDF(code, version, tc.revision, tc.sha, profile)
					if err := entry.Validate(); err == nil {
						t.Error("mismatched binding accepted")
					}
					table := Table{"invented": entry}
					if _, ok := table.Requirements("invented"); ok {
						t.Error("mismatched binding admitted")
					}
					if result, err := table.ParsePDF("invented", PDFInputs{}, tc.sha, nil); err == nil || err.Error() != "unknown parser" || result != nil {
						t.Error("mismatched binding reached parsing")
					}
					if result, err := entry.cisBinding.parse(PDFInputs{}, tc.sha, nil); err == nil || err.Error() != "source fingerprint mismatch" || result != nil {
						t.Error("direct callback accepted mismatched binding")
					}
				})
			}
		})
	}
}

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
	if !ok || entry.Revision != "4" || entry.EditionCode != "cisbenchgcpfoundation" || entry.EditionVersion != "v5.0.1" || entry.SourceSHA != sha || entry.Role != "text" || entry.Format != "pdf" || !entry.Layout || !entry.BBox || entry.OCRPages || entry.Replacement != 0 || !table.NeedsPDF(name) {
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
