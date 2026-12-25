package parse

import "testing"

func TestCISBenchmark_ProfilePins(t *testing.T) {
	allowed := map[string]cisPins{
		"cisbenchawscompute-v2-0-1-pdf":  {fieldPresence: true},
		"cisbenchawsdatabase-v2-1-1-pdf": {fieldPresence: true, headerBands: true, historyLimit: true},
		"cisbenchawsstorage-v1-0-1-pdf":  {fieldPresence: true, fieldSubhead: true},
	}
	set := map[string]func(*cisProfile){
		"field presence": func(p *cisProfile) { p.text.fieldSHA = cisTestFieldHash(1) },
		"header bands":   func(p *cisProfile) { p.summary.yesHeader, p.summary.noHeader = cisBand{379, 400}, cisBand{425, 450} },
		"history limit":  func(p *cisProfile) { p.regions.historyLimit = 5 },
		"field subhead":  func(p *cisProfile) { p.text.subheads = []cisFieldSubhead{{field: 1}} },
	}
	want := map[string]cisPins{
		"field presence": {fieldPresence: true},
		"header bands":   {headerBands: true},
		"history limit":  {historyLimit: true},
		"field subhead":  {fieldSubhead: true},
	}
	constants := map[string]func(*cisProfile){
		"none":            func(*cisProfile) {},
		"grid":            func(p *cisProfile) { p.gridSHA = cisFixtureDigest },
		"page width":      func(p *cisProfile) { p.geometry.width++ },
		"page count":      func(p *cisProfile) { p.regions.pages++ },
		"title tokens":    func(p *cisProfile) { p.titleTokens = !p.titleTokens },
		"ordinary limit":  func(p *cisProfile) { p.text.baseline++ },
		"lone Yes header": func(p *cisProfile) { p.summary.noHeader = cisBand{} },
	}
	specs := cisKnownBenchmarks()
	if len(specs) < 8 {
		t.Fatalf("known bindings: %d", len(specs))
	}
	for i, spec := range specs {
		if got := spec.profile().pins(); got != allowed[spec.id] {
			t.Errorf("%s sets pins %+v", spec.id, got)
		}
		if !cisBenchmarkProfileMatches(spec.sha, spec.profile()) {
			t.Errorf("%s rejected its own profile", spec.id)
		}
		if other := specs[(i+1)%len(specs)].sha; cisBenchmarkProfileMatches(cisFixtureDigest, spec.profile()) || cisBenchmarkProfileMatches(other, spec.profile()) {
			t.Errorf("%s profile accepted under another digest", spec.id)
		}
	}
	for name, pin := range set {
		t.Run(name, func(t *testing.T) {
			_, fixture := cisFixtureDocument()
			pin(&fixture)
			if got := fixture.pins(); got != want[name] {
				t.Errorf("wrong pin flags %+v", got)
			}
			profiles := map[string]cisProfile{"fixture": fixture}
			for _, spec := range specs {
				p := spec.profile()
				pin(&p)
				profiles[spec.id] = p
			}
			for id, base := range profiles {
				for constant, change := range constants {
					p := base
					change(&p)
					if cisBenchmarkProfileMatches(cisFixtureDigest, p) {
						t.Errorf("%s with %s changed accepted under an unlisted digest", id, constant)
					}
					for _, spec := range specs {
						if cisBenchmarkProfileMatches(spec.sha, p) {
							t.Errorf("%s with %s changed accepted under %s", id, constant, spec.id)
						}
					}
				}
			}
			in, _ := cisFixtureDocument()
			if nodes, err := cisBenchmarkPages(in, cisFixtureDigest, fixture); err == nil || nodes != nil || err.Error() != "source fingerprint mismatch" {
				t.Errorf("pinned profile parsed under an unlisted digest: %v", err)
			}
		})
	}
	_, plain := cisFixtureDocument()
	if !cisBenchmarkProfileMatches(cisFixtureDigest, plain) {
		t.Error("rejected a profile without pins")
	}
}
